package fily

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestWatchWindowsChanges(t *testing.T) {
	record := func(action uint32, name string) []byte {
		chars := windows.StringToUTF16(name)
		buf := make([]byte, 12+2*(len(chars)-1))
		binary.LittleEndian.PutUint32(buf[4:], action)
		binary.LittleEndian.PutUint32(buf[8:], uint32(len(buf)-12))
		for i, c := range chars[:len(chars)-1] {
			binary.LittleEndian.PutUint16(buf[12+2*i:], c)
		}
		return buf
	}
	root := t.TempDir()
	events := make(chan fsnotify.Event, 2)
	old := record(windows.FILE_ACTION_RENAMED_OLD_NAME, `相册\旧`)
	newName := record(windows.FILE_ACTION_RENAMED_NEW_NAME, `相册\新📷`)
	binary.LittleEndian.PutUint32(old, uint32(len(old)))
	require.NoError(t, sendWindowsChanges(context.Background(), root, append(old, newName...), events))
	require.Len(t, events, 2)
	require.Equal(t, fsnotify.Event{Name: filepath.Join(root, "相册", "旧"), Op: fsnotify.Rename}, <-events)
	require.Equal(t, fsnotify.Event{Name: filepath.Join(root, "相册", "新📷"), Op: fsnotify.Create}, <-events)
	for _, bad := range [][]byte{nil, old[:10], old[:13], old, record(windows.FILE_ACTION_ADDED, `..\outside`)} {
		require.ErrorIs(t, sendWindowsChanges(context.Background(), root, bad, events), fsnotify.ErrEventOverflow)
	}
}

func TestWatchWindowsStopPendingRead(t *testing.T) {
	source, err := newWatchSource(t.TempDir())
	require.NoError(t, err)
	source.close()
	select {
	case _, open := <-source.events:
		require.False(t, open)
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not release the bucket root")
	}
}
