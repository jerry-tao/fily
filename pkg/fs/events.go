package fs

import (
	"encoding/hex"
	"os"
	"path"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

func eventSource(actorSource string) string {
	switch actorSource {
	case db.FileEventSourceWeb,
		db.FileEventSourceAPI,
		db.FileEventSourceWebDAV,
		db.FileEventSourceWatch,
		db.FileEventSourceScan,
		db.FileEventSourceMusic,
		db.FileEventSourceDuplicates:
		return actorSource
	case "incremental":
		return db.FileEventSourceWatch
	case "full":
		return db.FileEventSourceScan
	default:
		return db.FileEventSourceSystem
	}
}

func normalizeEventPath(p string) string {
	return path.Clean("/" + p)
}

func fileEventFromIndexed(eventType, source string, bucket *db.Bucket, f *db.File) db.FileEvent {
	ev := db.FileEvent{
		Type:     eventType,
		Source:   eventSource(source),
		BucketID: bucket.ID,
		Bucket:   bucket.Name,
		Path:     normalizeEventPath(f.Path),
		IsDir:    f.IsDir,
		Size:     f.Size,
	}
	if !f.ModTime.IsZero() {
		t := f.ModTime.UTC()
		ev.ModTime = &t
	}
	if len(f.Checksum) == 8 {
		ev.Checksum = hex.EncodeToString(f.Checksum)
	}
	return ev
}

func fileEventFromInfo(eventType, source string, bucketID int, bucketName, p string, info os.FileInfo, checksum []byte) db.FileEvent {
	ev := db.FileEvent{
		Type:     eventType,
		Source:   eventSource(source),
		BucketID: bucketID,
		Bucket:   bucketName,
		Path:     normalizeEventPath(p),
	}
	if info != nil {
		ev.IsDir = info.IsDir()
		ev.Size = info.Size()
		if !info.ModTime().IsZero() {
			t := info.ModTime().UTC()
			ev.ModTime = &t
		}
	}
	if len(checksum) == 8 {
		ev.Checksum = hex.EncodeToString(checksum)
	}
	return ev
}

func recordFileEvents(database db.Database, events ...db.FileEvent) {
	if database == nil || len(events) == 0 {
		return
	}
	if err := database.RecordFileEvents(events...); err != nil {
		log.Error("record file event: ", err)
	}
}
