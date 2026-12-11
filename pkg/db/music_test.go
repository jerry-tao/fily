package db

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMusicCollectionRevisionAndMissingFile(t *testing.T) {
	database, err := Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()
	account, err := database.Accounts().CreateFirstAdmin("listener", "password")
	require.NoError(t, err)
	store := database.Music()
	collection, err := store.Collection(account.ID)
	require.NoError(t, err)
	require.Equal(t, 0, collection.Revision)
	collection.Contents = json.RawMessage(`{"playlists":[{"id":"a","name":"Queue","tracks":["91.2"]}],"snapshots":{"91.2":{"fileId":91}}}`)
	ok, err := store.SaveCollection(account.ID, collection)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = store.SaveCollection(account.ID, collection)
	require.NoError(t, err)
	require.False(t, ok)
	next, err := store.Collection(account.ID)
	require.NoError(t, err)
	require.Equal(t, 1, next.Revision)
	require.Equal(t, []int{91}, next.Missing)
	require.JSONEq(t, string(collection.Contents), string(next.Contents))
}
