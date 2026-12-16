package db

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAPITokensLifecycle(t *testing.T) {
	database, err := Initialize(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	store := database.Accounts()
	admin, err := store.CreateFirstAdmin("owner", "secret-pass")
	require.NoError(t, err)

	// Validation checks.
	_, _, err = store.CreateAPIToken(admin.ID, "   ", TokenPermRead, nil)
	require.ErrorIs(t, err, ErrTokenName)
	_, _, err = store.CreateAPIToken(admin.ID, "bad\nname", TokenPermRead, nil)
	require.ErrorIs(t, err, ErrTokenName)
	_, _, err = store.CreateAPIToken(admin.ID, strings.Repeat("a", 65), TokenPermRead, nil)
	require.ErrorIs(t, err, ErrTokenName)
	_, _, err = store.CreateAPIToken(admin.ID, "script", "admin", nil)
	require.ErrorIs(t, err, ErrTokenPermission)
	past := time.Now().Add(-time.Minute)
	_, _, err = store.CreateAPIToken(admin.ID, "expired", TokenPermRead, &past)
	require.ErrorIs(t, err, ErrTokenExpiry)

	// Create read-only and read-write tokens.
	exp := time.Now().Add(24 * time.Hour)
	readMeta, readPlain, err := store.CreateAPIToken(admin.ID, "MCP Readonly", TokenPermRead, &exp)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(readPlain, APITokenPrefix))
	require.Equal(t, readPlain[:len(APITokenPrefix)+7], readMeta.Prefix)
	require.Equal(t, TokenPermRead, readMeta.Permission)
	require.NotNil(t, readMeta.ExpiresAt)
	require.Nil(t, readMeta.LastUsedAt)

	writeMeta, writePlain, err := store.CreateAPIToken(admin.ID, "Backup Script", TokenPermWrite, nil)
	require.NoError(t, err)
	require.Equal(t, TokenPermWrite, writeMeta.Permission)
	require.Nil(t, writeMeta.ExpiresAt)

	// Authenticate valid token.
	authed, err := store.AuthenticateAPIToken(readPlain)
	require.NoError(t, err)
	require.NotNil(t, authed)
	require.Equal(t, admin.ID, authed.Account.ID)
	require.Equal(t, readMeta.ID, authed.Token.ID)
	require.Equal(t, TokenPermRead, authed.Token.Permission)

	// Reject unknown or malformed tokens.
	authed, err = store.AuthenticateAPIToken("not-a-fily-token")
	require.NoError(t, err)
	require.Nil(t, authed)
	authed, err = store.AuthenticateAPIToken(APITokenPrefix + "nonexistent")
	require.NoError(t, err)
	require.Nil(t, authed)

	// Touch updates last_used_at.
	usedAt := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, store.TouchAPIToken(readMeta.ID, usedAt))

	list, err := store.ListAPITokens(admin.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	var foundRead *APIToken
	for _, item := range list {
		if item.ID == readMeta.ID {
			foundRead = item
		}
	}
	require.NotNil(t, foundRead)
	require.NotNil(t, foundRead.LastUsedAt)
	require.Equal(t, usedAt.Unix(), foundRead.LastUsedAt.Unix())

	// Expired token cannot authenticate even if not revoked.
	_, err = store.db.Exec(`UPDATE api_tokens SET expires_at = unixepoch() - 10 WHERE id = ?`, writeMeta.ID)
	require.NoError(t, err)
	authed, err = store.AuthenticateAPIToken(writePlain)
	require.NoError(t, err)
	require.Nil(t, authed)

	// Revoke token hides it from list and blocks auth.
	require.NoError(t, store.RevokeAPIToken(admin.ID, readMeta.ID))
	require.ErrorIs(t, store.RevokeAPIToken(admin.ID, readMeta.ID), ErrTokenNotFound)
	require.ErrorIs(t, store.RevokeAPIToken(admin.ID+1, writeMeta.ID), ErrTokenNotFound)

	authed, err = store.AuthenticateAPIToken(readPlain)
	require.NoError(t, err)
	require.Nil(t, authed)

	list, err = store.ListAPITokens(admin.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, writeMeta.ID, list[0].ID)
}
