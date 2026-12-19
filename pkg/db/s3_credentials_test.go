package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestS3CredentialLifecycle(t *testing.T) {
	database, err := Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()

	accounts := database.Accounts()
	admin, err := accounts.CreateFirstAdmin("admin", "password123")
	require.NoError(t, err)

	cred, secret, err := accounts.CreateS3Credential(admin.ID, "AlphaFlow", TokenPermWrite, nil)
	require.NoError(t, err)
	require.NotEmpty(t, cred.AccessKeyID)
	require.NotEmpty(t, secret)
	require.Equal(t, TokenPermWrite, cred.Permission)

	list, err := accounts.ListS3Credentials(admin.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, cred.AccessKeyID, list[0].AccessKeyID)
	require.Empty(t, list[0].SecretAccessKey)

	authed, err := accounts.AuthenticateS3Credential(cred.AccessKeyID)
	require.NoError(t, err)
	require.NotNil(t, authed)
	require.Equal(t, admin.ID, authed.Account.ID)
	require.Equal(t, secret, authed.Credential.SecretAccessKey)

	usedAt := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, accounts.TouchS3Credential(cred.ID, usedAt))

	require.NoError(t, accounts.RevokeS3Credential(admin.ID, cred.ID))
	authed, err = accounts.AuthenticateS3Credential(cred.AccessKeyID)
	require.NoError(t, err)
	require.Nil(t, authed)
}
