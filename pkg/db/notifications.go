package db

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/log"
)

const (
	TaskSuccess  = "success"
	TaskWarning  = "warning"
	TaskFailed   = "failed"
	TaskDeferred = "deferred"
	TaskCanceled = "canceled"
)

type TaskRun struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	StartedAt  time.Time `json:"startedAt" db:"started_at"`
	FinishedAt time.Time `json:"finishedAt" db:"finished_at"`
	Status     string    `json:"status"`
	Summary    string    `json:"summary"`
}

func NewTaskRun(name string) TaskRun {
	return TaskRun{Name: name, StartedAt: time.Now().UTC(), Status: TaskSuccess}
}

// FinishTask saves one completed execution. A nonempty title also publishes
// its summary and details as a notification in the same transaction.
func (s *sqliteDB) FinishTask(run TaskRun, notificationTitle string, details ...NotificationDetail) {
	run.FinishedAt = time.Now().UTC()
	if err := s.saveActivity(&run, notificationTitle, run.Summary, details); err != nil {
		log.Error("save task run: ", err)
	}
}

func (s *sqliteDB) RecentTaskRuns() ([]TaskRun, error) {
	items := []TaskRun{}
	err := s.db.Select(&items, `SELECT id,name,started_at,finished_at,status,summary FROM task_runs ORDER BY id DESC`)
	return items, err
}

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
	if err := s.saveActivity(nil, title, content, details); err != nil {
		log.Error("save task notification: ", err)
	}
}

func (s *sqliteDB) saveActivity(run *TaskRun, title, content string, details []NotificationDetail) error {
	raw := "[]"
	if len(details) > 0 {
		data, err := json.Marshal(details)
		if err != nil {
			return err
		}
		raw = string(data)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if run != nil {
		if _, err := tx.Exec(`INSERT INTO task_runs(name,started_at,finished_at,status,summary) VALUES (?,?,?,?,?)`,
			run.Name, run.StartedAt, run.FinishedAt, run.Status, run.Summary); err != nil {
			return err
		}
	}
	if run == nil || title != "" {
		if _, err := insertNotification(tx, title, content, len(details), raw); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertNotification(tx *sql.Tx, title, content string, count int, raw string) (int64, error) {
	var id int64
	if err := tx.QueryRow("INSERT INTO notifications(title,content) VALUES (?,?) RETURNING id", title, content).Scan(&id); err != nil {
		return 0, err
	}
	_, err := tx.Exec("INSERT INTO notification_reports(notification_id,detail_count,details_json) VALUES (?,?,?)", id, count, raw)
	return id, err
}

func (s *sqliteDB) RecentNotifications() ([]Notification, error) {
	return s.listNotifications(20)
}

func (s *sqliteDB) AllNotifications() ([]Notification, error) {
	return s.listNotifications(-1)
}

func (s *sqliteDB) listNotifications(limit int) ([]Notification, error) {
	items := []Notification{}
	err := s.db.Select(&items, `SELECT n.id,n.title,n.content,coalesce(r.state,'') AS duplicate_state,
		s.notification_id IS NOT NULL AS has_similar_images,
		d.created_at, coalesce(d.detail_count,0) AS detail_count
		FROM notifications n LEFT JOIN duplicate_reports r ON r.notification_id=n.id
		LEFT JOIN notification_reports d ON d.notification_id=n.id
		LEFT JOIN similar_image_reports s ON s.notification_id=n.id ORDER BY n.id DESC LIMIT ?`, limit)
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
