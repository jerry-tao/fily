package http

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestAuditLogViewer(t *testing.T) {
	root := t.TempDir()
	store, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	accounts := store.Accounts()
	admin, err := accounts.CreateFirstAdmin("owner", "password")
	require.NoError(t, err)
	token, err := accounts.NewSession(admin.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	service := New()
	service.RegisterAuditLogs(NewAuth(accounts), root)
	get := func(query, session string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/system/audit-logs"+query, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		w := httptest.NewRecorder()
		service.router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		return w
	}
	get("", "", http.StatusUnauthorized)
	get("?file=audit.log", "", http.StatusUnauthorized)
	require.JSONEq(t, `{"enabled":false,"files":[]}`, get("", token, 200).Body.String())
	audit.Init(root)
	audit.Enable()
	t.Cleanup(audit.Close)
	audit.Audit("test", "latest")
	dir := filepath.Join(root, "logs")
	const archive = "audit-2026-12-10T12-30-00.123.log"
	const old = "audit-2026-12-09T12-30-00.123.log"
	data := strings.Repeat("{\"path\":\"/照片/漫步.jpg\"}\n", 25000) + "{\"path\":\"/last\"}\n"
	for name, content := range map[string]string{archive: data, old: "old", "fily.log": "secret", "audit-other.log": "secret"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0600))
	}
	const link = "audit-2026-12-11T12-30-00.123.log"
	if os.Symlink(filepath.Join(dir, "fily.log"), filepath.Join(dir, link)) == nil {
		get("?file="+link, token, 404)
	}
	for _, invalid := range []string{"", "fily.log", "audit-other.log", "audit.log%2f..", "..%2faudit.log", "..%5csettings.db"} {
		get("?file="+invalid, token, 404)
	}
	var result struct {
		Enabled bool
		Files   []audit.FileInfo
	}
	require.NoError(t, json.Unmarshal(get("", token, 200).Body.Bytes(), &result))
	require.True(t, result.Enabled)
	require.Len(t, result.Files, 3)
	require.Equal(t, "audit.log", result.Files[0].Name)
	require.Equal(t, archive, result.Files[1].Name)
	require.Equal(t, old, result.Files[2].Name)
	require.EqualValues(t, len(data), result.Files[1].Size)
	const current = "?file=audit.log&preview=1"
	first := get(current, token, 200).Body.String()
	require.Contains(t, first, "latest")
	audit.Audit("test", "appended")
	require.Equal(t, first, get(current+"&before="+strconv.FormatInt(result.Files[0].Size, 10), token, 200).Body.String())
	require.Contains(t, get(current, token, 200).Body.String(), "appended")

	// Existing archives remain readable after logging is turned off.
	audit.Disable()
	const preview = "?file=" + archive + "&preview=1"
	var joined, cursor string
	for page := 0; ; page++ {
		require.Less(t, page, 5)
		w := get(preview+cursor, token, 200)
		require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
		require.Contains(t, w.Header().Get("Content-Security-Policy"), "sandbox")
		require.LessOrEqual(t, w.Body.Len(), maxTextPreviewBytes)
		require.True(t, strings.HasPrefix(w.Body.String(), "{"))
		if page == 0 {
			require.Contains(t, w.Body.String(), "/last")
		}
		joined = w.Body.String() + joined
		before := w.Header().Get("X-Preview-Before")
		if before == "" {
			break
		}
		cursor = "&before=" + before
	}
	require.Equal(t, data, joined)
	get(preview+"&before=-1", token, 400)
	get(preview+"&before=99999999", token, 409)
	get(preview+"&before=3", token, 409)
	download := get("?file="+archive, token, 200)
	require.Contains(t, download.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, data, download.Body.String())
	require.NoError(t, os.Remove(filepath.Join(dir, archive)))
	get(preview, token, 404)

	// A valid session is insufficient without the administrator flag.
	conn, err := sql.Open("sqlite3", filepath.Join(root, "fily.db"))
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Exec("UPDATE accounts SET is_admin=0 WHERE id=?", admin.ID)
	require.NoError(t, err)
	get("", token, 403)
	get("?file=audit.log&preview=1", token, 403)
	get("?file=audit.log", token, 403)
}
