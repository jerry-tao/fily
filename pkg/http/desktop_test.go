package http

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestDesktopListenRestartAndRecovery(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	accounts := database.Accounts()
	first, unavailable, err := listenDesktop(accounts, true)
	require.NoError(t, err)
	require.Empty(t, unavailable)
	addr := first.Addr().(*net.TCPAddr).AddrPort()
	require.Equal(t, "127.0.0.1", addr.Addr().String())
	require.NotZero(t, addr.Port())
	saved, err := accounts.DesktopAddress()
	require.NoError(t, err)
	require.Equal(t, addr, saved)
	_, err = accounts.CreateFirstAdminWithAddress("owner", "password", addr)
	require.NoError(t, err)
	require.NoError(t, database.Close())

	database, err = db.Initialize(root)
	require.NoError(t, err)
	defer database.Close()
	accounts = database.Accounts()
	// A busy saved port gets a local recovery listener without losing the setting.
	temporary, unavailable, err := listenDesktop(accounts, false)
	require.NoError(t, err)
	require.Equal(t, addr.String(), unavailable)
	require.True(t, temporary.Addr().(*net.TCPAddr).IP.IsLoopback())
	require.NotEqual(t, addr.String(), temporary.Addr().String())
	require.NoError(t, temporary.Close())
	require.NoError(t, first.Close())

	restarted, unavailable, err := listenDesktop(accounts, false)
	require.NoError(t, err)
	defer restarted.Close()
	require.Empty(t, unavailable)
	require.Equal(t, addr.String(), restarted.Addr().String())
}

func TestDesktopUpgradeKeepsExistingAdmin(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer database.Close()
	accounts := database.Accounts()
	_, err = accounts.CreateFirstAdmin("owner", "password")
	require.NoError(t, err)
	listener, _, err := listenDesktop(accounts, false)
	require.NoError(t, err)
	defer listener.Close()
	saved, err := accounts.DesktopAddress()
	require.NoError(t, err)
	require.Equal(t, listener.Addr().String(), saved.String())
	require.True(t, saved.Addr().IsLoopback())
	needed, err := accounts.NeedsSetup()
	require.NoError(t, err)
	require.False(t, needed)
}

func TestDesktopSetupAndSettings(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer database.Close()
	accounts := database.Accounts()
	// An uninitialized workspace may never expose setup through a saved LAN IP.
	require.NoError(t, accounts.SaveDesktopAddress(netip.MustParseAddrPort("0.0.0.0:8000")))
	auth := NewAuth(accounts)
	server := New()
	listener, _, err := server.ListenDesktop(auth, true)
	require.NoError(t, err)
	defer listener.Close()
	current := listener.Addr().(*net.TCPAddr).AddrPort()
	require.Equal(t, "127.0.0.1", current.Addr().String())
	server.Register("/api/auth/", auth.Routes())
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		server.router.ServeHTTP(w, r)
		return w
	}
	const endpoint = "/api/system/listen"
	const setup = "/api/auth/setup"
	local := fmt.Sprintf(`{"ip":"127.0.0.1","port":%d}`, current.Port())
	require.JSONEq(t, `{"needsSetup":true,"account":null,"listen":`+local+`}`,
		call("GET", "/api/auth/status", "", nil).Body.String())
	require.Equal(t, 401, call("PUT", endpoint, local, nil).Code)
	create := func(address string) *httptest.ResponseRecorder {
		return call("POST", setup, `{"username":"owner","password":"password","listen":`+address+`}`, nil)
	}
	for _, input := range []string{
		`{"ip":"localhost","port":12345}`, `{"ip":"","port":12345}`,
		`{"ip":"127.0.0.1","port":0}`, `{"ip":"127.0.0.1","port":65536}`,
	} {
		require.Equal(t, 400, create(input).Code)
	}
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer busy.Close()
	occupied := fmt.Sprintf(`{"ip":"127.0.0.1","port":%d}`, busy.Addr().(*net.TCPAddr).Port)
	require.Equal(t, 409, create(occupied).Code)
	// Changing only the IP to a wildcard must not conflict with our own port.
	wildcard := fmt.Sprintf(`{"ip":"0.0.0.0","port":%d}`, current.Port())
	response := create(wildcard)
	require.Equal(t, 200, response.Code, response.Body.String())
	cookie := response.Result().Cookies()[0]
	require.Equal(t, 409, create(local).Code)
	require.Equal(t, 401, call("GET", endpoint, "", nil).Code)
	require.Equal(t, 409, call("PUT", endpoint, occupied, cookie).Code)
	require.JSONEq(t, `{"current":`+wildcard+`,"saved":`+wildcard+`}`, call("GET", endpoint, "", cookie).Body.String())
	var setupResult authStatus
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &setupResult))
	require.NotNil(t, setupResult.Restart)
	require.Equal(t, "http://"+current.String()+"/", setupResult.Restart.URL)
	check := endpoint + "/ready?id=" + setupResult.Restart.ID
	require.Equal(t, 204, call("GET", check, "", nil).Code)
	require.Equal(t, 200, call("PUT", endpoint, local, cookie).Code)
	require.Equal(t, 404, call("GET", check, "", nil).Code)
	require.JSONEq(t, `{"current":`+local+`,"saved":`+local+`}`, call("GET", endpoint, "", cookie).Body.String())
	saved, err := accounts.DesktopAddress()
	require.NoError(t, err)
	require.Equal(t, current, saved)
}

// Exercise a real http.Server so closing the socket cannot silently drop the
// setup response, break Accept, or leave the previous port listening.
func TestDesktopLiveRestart(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	defer database.Close()
	auth := NewAuth(database.Accounts())
	service := New()
	listener, _, err := service.ListenDesktop(auth, true)
	require.NoError(t, err)
	service.Register("/api/auth/", auth.Routes())
	finish := make(chan struct{})
	service.Register("/transfer", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "before")
		_ = http.NewResponseController(w).Flush()
		select {
		case <-finish:
			_, _ = io.WriteString(w, "after")
		case <-r.Context().Done():
		}
	}))
	server := service.HTTPServer(listener.Addr().String())
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	defer func() {
		require.NoError(t, server.Close())
		require.ErrorIs(t, <-done, http.ErrServerClosed)
	}()
	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	old := listener.Addr().String()
	url := "http://" + old + "/"
	var cookie *http.Cookie
	call := func(method, path, body string, code int) *restartTarget {
		t.Helper()
		req, err := http.NewRequest(method, url+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, err := client.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, code, res.StatusCode)
		if code != 200 {
			return nil
		}
		if cookies := res.Cookies(); len(cookies) > 0 {
			cookie = cookies[0]
		}
		var result struct {
			Restart *restartTarget `json:"restart"`
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&result))
		return result.Restart
	}
	verify := func(target *restartTarget) {
		t.Helper()
		require.NotNil(t, target)
		require.NotEmpty(t, target.ID)
		require.Equal(t, "http://"+listener.Addr().String()+"/", target.URL)
		select {
		case <-listener.Changed():
		default:
			t.Fatal("tray did not receive a restart notification")
		}
		url = target.URL
		call("GET", "api/system/listen/ready?id="+target.ID, "", 204)
		call("GET", "api/system/listen", "", 200)
	}
	// A failed account insert restores the original listener, even on the same port.
	call("POST", "api/auth/setup", `{"username":"","password":"test"}`, 400)
	call("GET", "api/auth/status", "", 200)
	verify(call("POST", "api/auth/setup", `{"username":"owner","password":"test"}`, 200))
	require.Equal(t, old, listener.Addr().String())
	next, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer next.Close()
	edit := fmt.Sprintf(`{"ip":"127.0.0.1","port":%d}`, next.Addr().(*net.TCPAddr).Port)
	call("PUT", "api/system/listen", edit, 409)
	require.Equal(t, old, listener.Addr().String())

	// An active response can finish, but the same connection must not serve
	// another request on the obsolete address.
	conn, err := net.DialTimeout("tcp", old, time.Second)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	reader := bufio.NewReader(conn)
	get := func(path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("GET", "http://"+old+path, nil)
		require.NoError(t, err)
		require.NoError(t, req.Write(conn))
		response, err := http.ReadResponse(reader, req)
		require.NoError(t, err)
		return response
	}
	transfer := get("/transfer")
	require.NoError(t, next.Close())
	verify(call("PUT", "api/system/listen", edit, 200))
	require.Equal(t, next.Addr().String(), listener.Addr().String())
	close(finish)
	data, err := io.ReadAll(transfer.Body)
	transfer.Body.Close()
	require.NoError(t, err)
	require.Equal(t, "beforeafter", string(data))
	stale := get("/api/auth/status")
	stale.Body.Close()
	require.Equal(t, http.StatusMisdirectedRequest, stale.StatusCode)
	free, err := net.Listen("tcp4", old)
	require.NoError(t, err)
	free.Close()
}

func TestStandaloneListenPersistenceAndFallback(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	accounts := database.Accounts()
	service := New()
	first, unavailable, err := service.Listen(NewAuth(accounts), "127.0.0.1:0")
	require.NoError(t, err)
	require.Empty(t, unavailable)
	addr := first.Addr().(*net.TCPAddr).AddrPort()
	saved, err := accounts.DesktopAddress()
	require.NoError(t, err)
	require.Equal(t, addr, saved)
	require.NoError(t, database.Close())

	// When the saved address is busy, standalone falls back to defaultAddr without losing it.
	database, err = db.Initialize(root)
	require.NoError(t, err)
	defer database.Close()
	accounts = database.Accounts()
	fallback, unavailable, err := New().Listen(NewAuth(accounts), "127.0.0.1:0")
	require.NoError(t, err)
	require.Equal(t, addr.String(), unavailable)
	require.NotEqual(t, addr.String(), fallback.Addr().String())
	require.NoError(t, fallback.Close())
	require.NoError(t, first.Close())

	// Once free again, startup reuses the saved address even if defaultAddr differs.
	reused, unavailable, err := New().Listen(NewAuth(accounts), "127.0.0.1:0")
	require.NoError(t, err)
	defer reused.Close()
	require.Empty(t, unavailable)
	require.Equal(t, addr.String(), reused.Addr().String())
}
