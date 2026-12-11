package db

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestFirstAccountAndSessionsSurviveRestart(t *testing.T) {
	root := t.TempDir()
	database, err := Initialize(root)
	require.NoError(t, err)
	store := database.Accounts()
	start := make(chan struct{})
	type result struct {
		admin *Account
		err   error
	}
	results := make(chan result, 4)
	for i := 0; i < cap(results); i++ {
		go func(i int) {
			<-start
			admin, err := store.CreateFirstAdmin(fmt.Sprint("owner", i), "a password")
			results <- result{admin, err}
		}(i)
	}
	close(start)
	var winner *Account
	for i := 0; i < cap(results); i++ {
		r := <-results
		if r.err != nil {
			require.ErrorIs(t, r.err, ErrSetupComplete)
			continue
		}
		require.Nil(t, winner)
		winner = r.admin
	}
	require.NotNil(t, winner)
	require.True(t, winner.IsAdmin)
	var hash string
	require.NoError(t, store.db.QueryRow("SELECT password_hash FROM accounts").Scan(&hash))
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte("a password")))
	token, err := store.NewSession(winner.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	expired, err := store.NewSession(winner.ID, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.NoError(t, database.Close())

	database, err = Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	store = database.Accounts()
	empty, err := store.NeedsSetup()
	require.NoError(t, err)
	require.False(t, empty)
	account, err := store.Authenticate(winner.Username, "a password")
	require.NoError(t, err)
	require.Equal(t, winner, account)
	account, err = store.SessionAccount(token)
	require.NoError(t, err)
	require.Equal(t, winner, account)
	account, err = store.SessionAccount(expired)
	require.NoError(t, err)
	require.Nil(t, account)
}
