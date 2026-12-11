package http

import (
	"database/sql"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestWebDAVBucketTransfers(t *testing.T) {
	state := t.TempDir()
	database, err := db.Initialize(state)
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	files := fs.NewFSWithHashPolicy(database, func() bool { return true })
	newBucket := func(name string) db.Bucket {
		b := db.Bucket{Name: name, Location: t.TempDir()}
		b.MarkerID, err = fs.BindBucketMarker(b.Location, "")
		require.NoError(t, err)
		require.NoError(t, database.CreateBucket(&b))
		require.NoError(t, files.IndexBucket(name))
		return b
	}
	src, dst := newBucket("source"), newBucket("target")
	server := httptest.NewServer(NewWebDAVServer("/webdav", fs.ToWebDAVFileSystem(files)))
	t.Cleanup(server.Close)
	request := func(method, resource, body string, headers map[string]string, status int) string {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+"/webdav"+resource, strings.NewReader(body))
		require.NoError(t, err)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, status, resp.StatusCode, "%s %s: %s", method, resource, data)
		return string(data)
	}
	dest := func(p string) map[string]string { return map[string]string{"Destination": server.URL + "/webdav" + p} }
	check := func(b db.Bucket, name, want string) *db.File {
		t.Helper()
		require.Equal(t, want, request("GET", "/"+b.Name+name, "", nil, 200))
		data, err := os.ReadFile(filepath.Join(b.Location, name))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
		row, err := database.GetFile(b.ID, name)
		require.NoError(t, err)
		require.EqualValues(t, len(data), row.Size)
		sum, err := fs.XXHash(strings.NewReader(want))
		require.NoError(t, err)
		require.Equal(t, sum, row.Checksum)
		return row
	}

	request("MKCOL", "/source/a_b", "", nil, 201)
	request("MKCOL", "/source/a_b/", "", nil, 405)
	request("MKCOL", "/source/missing/child", "", nil, 409)
	_, err = os.Stat(filepath.Join(src.Location, "missing"))
	require.ErrorIs(t, err, os.ErrNotExist)

	// PhotoSync can create the same collection from several uploads at once.
	const clients = 8
	start := make(chan struct{})
	statuses := make(chan int, clients)
	for range clients {
		go func() {
			req := httptest.NewRequest("MKCOL", "/webdav/source/concurrent", nil)
			resp := httptest.NewRecorder()
			<-start
			server.Config.Handler.ServeHTTP(resp, req)
			statuses <- resp.Code
		}()
	}
	close(start)
	counts := map[int]int{}
	for range clients {
		counts[<-statuses]++
	}
	require.Equal(t, map[int]int{201: 1, 405: clients - 1}, counts)
	require.Contains(t, request("PROPFIND", "/source/", "", map[string]string{"Depth": "1"}, 207), "/webdav/source/concurrent")
	request("MKCOL", "/source/a_b/nested", "", nil, 201)
	request("PUT", "/source/a_b/nested/content", "a longer payload", nil, 201)
	first := check(src, "/a_b/nested/content", "a longer payload")
	request("PUT", "/source/a_b/nested/content", "short", nil, 204)
	require.Equal(t, first.ID, check(src, "/a_b/nested/content", "short").ID)
	request("PUT", "/source/aXb", "sibling", nil, 201)

	request("COPY", "/source/a_b/nested/content", "", dest("/target/duplicate"), 201)
	check(dst, "/duplicate", "short")
	request("PUT", "/target/duplicate", "prior contents", nil, 204)
	h := dest("/target/duplicate")
	h["Overwrite"] = "F"
	request("COPY", "/source/a_b/nested/content", "", h, 412)
	check(dst, "/duplicate", "prior contents")
	request("COPY", "/source/a_b/nested/content", "", dest("/target/duplicate"), 204)
	check(dst, "/duplicate", "short")

	lockBody := `<D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
	var held struct {
		Token string `xml:"lockdiscovery>activelock>locktoken>href"`
	}
	require.NoError(t, xml.Unmarshal([]byte(request("LOCK", "/target/duplicate", lockBody, map[string]string{"Depth": "0"}, 200)), &held))
	require.NotEmpty(t, held.Token)
	request("MKCOL", "/target/duplicate", "", nil, 423)
	request("MKCOL", "/target/duplicate", "", map[string]string{"If": "(<" + held.Token + ">)"}, 405)
	request("COPY", "/source/a_b/nested/content", "", dest("/target/duplicate"), 423)
	authorized := dest("/target/duplicate")
	authorized["If"] = "<" + authorized["Destination"] + "> (<" + held.Token + ">)"
	request("COPY", "/source/a_b/nested/content", "", authorized, 204)
	request("UNLOCK", "/target/duplicate", "", map[string]string{"Lock-Token": "<" + held.Token + ">"}, 204)

	shallow := dest("/target/empty")
	shallow["Depth"] = "0"
	request("COPY", "/source/a_b", "", shallow, 201)
	request("GET", "/target/empty/nested/content", "", nil, 404)

	request("MKCOL", "/target/tree", "", nil, 201)
	request("PUT", "/target/tree/old", "original child", nil, 201)
	old := check(dst, "/tree/old", "original child")

	// Force Commit (after the disk rename) to fail using a deferred foreign key.
	inject, err := sql.Open("sqlite3", filepath.Join(state, "fily.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = inject.Close() })
	_, err = inject.Exec(`CREATE TABLE dav_failure (bucket_id INTEGER REFERENCES buckets(id) DEFERRABLE INITIALLY DEFERRED);
		CREATE TRIGGER fail_copy AFTER INSERT ON files WHEN NEW.path = '/tree/nested/content'
		BEGIN INSERT INTO dav_failure VALUES (-1); END;`)
	require.NoError(t, err)
	request("COPY", "/source/a_b", "", dest("/target/tree"), 500)
	require.Equal(t, old.ID, check(dst, "/tree/old", "original child").ID)
	check(src, "/a_b/nested/content", "short")
	request("GET", "/target/tree/nested/content", "", nil, 404)
	_, err = inject.Exec("DROP TRIGGER fail_copy")
	require.NoError(t, err)
	request("COPY", "/source/a_b", "", dest("/target/tree"), 204)
	check(dst, "/tree/nested/content", "short")
	request("GET", "/target/tree/old", "", nil, 404)

	// Failure while reading a directory must not leave a partial replacement.
	require.NoError(t, os.Rename(filepath.Join(src.Location, "a_b/nested/content"), filepath.Join(src.Location, "held")))
	request("COPY", "/source/a_b", "", dest("/target/tree"), 403)
	check(dst, "/tree/nested/content", "short")
	require.NoError(t, os.Rename(filepath.Join(src.Location, "held"), filepath.Join(src.Location, "a_b/nested/content")))
	// A directory cannot be copied over one of its ancestors or descendants.
	request("COPY", "/source/a_b", "", dest("/source/a_b/nested/copy"), 403)
	request("COPY", "/source/a_b/nested", "", dest("/source/a_b"), 403)
	check(src, "/a_b/nested/content", "short")

	request("MOVE", "/source/a_b/", "", dest("/target/renamed/"), 201)
	moved := check(dst, "/renamed/nested/content", "short")
	require.Equal(t, first.ID, moved.ID)
	require.Equal(t, "/renamed/nested", moved.Directory)
	require.Contains(t, request("PROPFIND", "/target/renamed/nested/", "", map[string]string{"Depth": "1"}, 207), "/webdav/target/renamed/nested/content")
	request("GET", "/source/a_b/nested/content", "", nil, 404)
	check(src, "/aXb", "sibling")
	for _, b := range []db.Bucket{src, dst} {
		entries, err := os.ReadDir(filepath.Join(b.Location, ".tmp"))
		require.NoError(t, err)
		require.Empty(t, entries)
	}
}
