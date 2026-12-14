package fily

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"runtime"

	"github.com/fsnotify/fsnotify"
	"golang.org/x/sys/windows"
)

// Handles on descendants can prevent Windows from renaming a parent folder.
// Register one recursive read at the bucket root before the first index starts.
func newWatchSource(root string) (*watchSource, error) {
	name, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	dir, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	signal, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(dir)
		return nil, err
	}
	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES
	var buf [64 * 1024]byte // Maximum supported by network shares.
	var ov windows.Overlapped
	var pinned runtime.Pinner
	pinned.Pin(&buf[0])
	pinned.Pin(&ov)
	cleanup := func() {
		pinned.Unpin()
		windows.CloseHandle(signal)
		windows.CloseHandle(dir)
	}
	read := func() error {
		ov = windows.Overlapped{HEvent: signal}
		return windows.ReadDirectoryChanges(dir, &buf[0], uint32(len(buf)), true, mask, nil, &ov, 0)
	}
	if err := read(); err != nil {
		cleanup()
		return nil, err
	}
	events := make(chan fsnotify.Event)
	errs := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		defer close(events)
		defer close(errs)
		defer cleanup()
		for {
			// Register cancellation after queuing each read, so cancellation
			// between reads cannot strand a pending operation on shutdown.
			cancelled := make(chan struct{})
			stop := context.AfterFunc(ctx, func() {
				_ = windows.CancelIoEx(dir, &ov)
				close(cancelled)
			})
			var n uint32
			err := windows.GetOverlappedResult(dir, &ov, &n, true)
			if !stop() {
				<-cancelled
				return
			}
			if err != nil {
				errs <- err
				return
			}
			if err := sendWindowsChanges(ctx, root, buf[:n], events); err != nil {
				errs <- err
				return
			}
			if ctx.Err() != nil {
				return
			}
			if err := read(); err != nil {
				errs <- err
				return
			}
		}
	}()
	return &watchSource{events: events, errors: errs, close: cancel}, nil
}

// FILE_NOTIFY_INFORMATION records contain byte offsets and UTF-16 names.
// On overflow or incomplete records, reconnect and reconcile the whole bucket.
func sendWindowsChanges(ctx context.Context, root string, data []byte, events chan<- fsnotify.Event) error {
	const header = 12
	for len(data) >= header {
		next := int(binary.LittleEndian.Uint32(data))
		action := binary.LittleEndian.Uint32(data[4:])
		size := int(binary.LittleEndian.Uint32(data[8:]))
		if size <= 0 || size%2 != 0 || size > len(data)-header ||
			(next != 0 && (next < header+size || next > len(data))) {
			return fsnotify.ErrEventOverflow
		}
		var op fsnotify.Op
		switch action {
		case windows.FILE_ACTION_ADDED, windows.FILE_ACTION_RENAMED_NEW_NAME:
			op = fsnotify.Create
		case windows.FILE_ACTION_REMOVED:
			op = fsnotify.Remove
		case windows.FILE_ACTION_RENAMED_OLD_NAME:
			op = fsnotify.Rename
		case windows.FILE_ACTION_MODIFIED:
			op = fsnotify.Write
		default:
			return fsnotify.ErrEventOverflow
		}
		name := make([]uint16, size/2)
		for i := range name {
			name[i] = binary.LittleEndian.Uint16(data[header+i*2:])
		}
		rel := windows.UTF16ToString(name)
		if !filepath.IsLocal(rel) {
			return fsnotify.ErrEventOverflow
		}
		select {
		case events <- fsnotify.Event{Name: filepath.Join(root, rel), Op: op}:
		case <-ctx.Done():
			return ctx.Err()
		}
		if next == 0 {
			return nil
		}
		data = data[next:]
	}
	return fsnotify.ErrEventOverflow
}
