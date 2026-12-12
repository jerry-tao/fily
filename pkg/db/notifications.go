package db

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/log"
)

type Notification struct {
	HasSimilarImages bool       `json:"hasSimilarImages,omitempty" db:"has_similar_images"`
	DuplicateState   string     `json:"duplicateState,omitempty" db:"duplicate_state"`
	ID               int64      `json:"id"`
	Title            string     `json:"title"`
	Content          string     `json:"content"`
	CreatedAt        *time.Time `json:"createdAt,omitempty" db:"created_at"`
	DetailCount      int        `json:"detailCount,omitempty" db:"detail_count"`
}

// Store the bucket name and relative path as they were at scan time. Files
// may be renamed or deleted before the user opens the notification.
type NotificationDetail struct {
	BucketID int    `json:"bucketId,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
	Path     string `json:"path,omitempty"`
	Reason   string `json:"reason"`
}

func (b *Bucket) IndexIssue(path, reason string) NotificationDetail {
	// Filesystem errors may repeat the full server path. The bucket and
	// relative path are already shown separately in the details view.
	if b.Location != "" {
		reason = strings.ReplaceAll(reason, b.Location, b.Name)
	}
	return NotificationDetail{BucketID: b.ID, Bucket: b.Name, Path: path, Reason: reason}
}

func (s *sqliteDB) Notify(title, content string, details ...NotificationDetail) {
	if err := s.saveNotification(title, content, details); err != nil {
		log.Error("save task notification: ", err)
	}
}

func (s *sqliteDB) saveNotification(title, content string, details []NotificationDetail) error {
	if details == nil {
		details = []NotificationDetail{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRow("INSERT INTO notifications(title,content) VALUES (?,?) RETURNING id", title, content).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO notification_reports(notification_id,detail_count,details_json) VALUES (?,?,?)", id, len(details), string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteDB) RecentNotifications() ([]Notification, error) {
	items := []Notification{}
	err := s.db.Select(&items, `SELECT n.id,n.title,n.content,coalesce(r.state,'') AS duplicate_state,
		s.notification_id IS NOT NULL AS has_similar_images,
		d.created_at, coalesce(d.detail_count,0) AS detail_count
		FROM notifications n LEFT JOIN duplicate_reports r ON r.notification_id=n.id
		LEFT JOIN notification_reports d ON d.notification_id=n.id
		LEFT JOIN similar_image_reports s ON s.notification_id=n.id ORDER BY n.id DESC`)
	return items, err
}

func (s *sqliteDB) NotificationDetails(id int64) ([]NotificationDetail, error) {
	var raw string
	if err := s.db.QueryRow("SELECT details_json FROM notification_reports WHERE notification_id=?", id).Scan(&raw); err != nil {
		return nil, err
	}
	var details []NotificationDetail
	err := json.Unmarshal([]byte(raw), &details)
	return details, err
}
