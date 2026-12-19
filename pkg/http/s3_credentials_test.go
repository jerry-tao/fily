package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestS3CredentialsAPI(t *testing.T) {
	database, err := db.Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	auth := NewAuth(database.Accounts())
	server := New()
	server.Register("/api/auth/", auth.Routes())

	doReq := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, path, nil)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		server.router.ServeHTTP(w, r)
		return w
	}

	setup := doReq("POST", "/api/auth/setup", `{"username":"owner","password":"password123"}`, nil)
	require.Equal(t, http.StatusOK, setup.Code)
	session := setup.Result().Cookies()[0]

	// Unauthenticated request rejected.
	require.Equal(t, http.StatusUnauthorized, doReq("GET", "/api/auth/s3-credentials", "", nil).Code)

	// Create S3 credential.
	created := doReq("POST", "/api/auth/s3-credentials", `{"name":"Obsidian","permission":"write"}`, session)
	require.Equal(t, http.StatusCreated, created.Code)
	var createdResp struct {
		AccessKeyID     string           `json:"accessKeyId"`
		SecretAccessKey string           `json:"secretAccessKey"`
		Item            *db.S3Credential `json:"item"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &createdResp))
	require.NotEmpty(t, createdResp.AccessKeyID)
	require.NotEmpty(t, createdResp.SecretAccessKey)
	require.Equal(t, "Obsidian", createdResp.Item.Name)

	// List hides secretAccessKey.
	listed := doReq("GET", "/api/auth/s3-credentials", "", session)
	require.Equal(t, http.StatusOK, listed.Code)
	require.NotContains(t, listed.Body.String(), createdResp.SecretAccessKey)

	// Revoke credential.
	revoked := doReq("DELETE", "/api/auth/s3-credentials/"+strconv.Itoa(createdResp.Item.ID), "", session)
	require.Equal(t, http.StatusNoContent, revoked.Code)

	// Listing after revoke returns empty.
	listedAfter := doReq("GET", "/api/auth/s3-credentials", "", session)
	require.Equal(t, http.StatusOK, listedAfter.Code)
	var items []*db.S3Credential
	require.NoError(t, json.Unmarshal(listedAfter.Body.Bytes(), &items))
	require.Empty(t, items)
}
