package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceAuthentication(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	auth := NewAuth(database.Accounts())
	server := New()
	server.Register("/api/auth/", auth.Routes())
	resource := auth.Protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server.Register("/api/", resource)
	server.RegisterHandler("/webdav/", resource)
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
	require.JSONEq(t, `{"needsSetup":true,"account":null}`, call("GET", "/api/auth/status", "", nil).Body.String())
	require.Equal(t, 401, call("GET", "/api/buckets", "", nil).Code)
	require.Equal(t, 400, call("POST", "/api/auth/setup", `{"username":"  ","password":"123"}`, nil).Code)
	require.Equal(t, 400, call("POST", "/api/auth/setup", `{"username":"owner","password":""}`, nil).Code)
	credentials := `{"username":"owner","password":"a password","isAdmin":false}`
	created := call("POST", "/api/auth/setup", credentials, nil)
	require.Equal(t, 200, created.Code)
	require.JSONEq(t, `{"needsSetup":false,"account":{"id":1,"username":"owner","isAdmin":true}}`, created.Body.String())
	cookies := created.Result().Cookies()
	require.Len(t, cookies, 1)
	cookie := cookies[0]
	require.True(t, cookie.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Equal(t, "/", cookie.Path)
	require.JSONEq(t, created.Body.String(), call("GET", "/api/auth/status", "", cookie).Body.String())
	require.Equal(t, 204, call("GET", "/api/buckets", "", cookie).Code)
	require.Equal(t, 409, call("POST", "/api/auth/setup", credentials, nil).Code)
	require.Equal(t, 401, call("POST", "/api/auth/login", `{"username":"owner","password":"wrong"}`, nil).Code)
	second := call("POST", "/api/auth/login", credentials, nil)
	require.Equal(t, 200, second.Code)
	require.NotEqual(t, cookie.Value, second.Result().Cookies()[0].Value)
	require.Equal(t, 204, call("POST", "/api/auth/logout", "{}", cookie).Code)
	require.Equal(t, 401, call("GET", "/api/buckets", "", cookie).Code)
	require.Equal(t, 204, call("GET", "/api/buckets", "", second.Result().Cookies()[0]).Code)
	require.JSONEq(t, `{"needsSetup":false,"account":null}`, call("GET", "/api/auth/status", "", cookie).Body.String())

	dav := call("PROPFIND", "/webdav/", "", nil)
	require.Equal(t, 401, dav.Code)
	require.Contains(t, dav.Header().Get("WWW-Authenticate"), "Basic")
	r := httptest.NewRequest("PROPFIND", "/webdav/", nil)
	r.SetBasicAuth("owner", "a password")
	w := httptest.NewRecorder()
	server.router.ServeHTTP(w, r)
	require.Equal(t, 204, w.Code)
}
