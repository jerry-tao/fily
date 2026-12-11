package db

import "github.com/jerry-tao/fily/pkg/log"

type Notification struct {
	HasSimilarImages bool   `json:"hasSimilarImages,omitempty" db:"has_similar_images"`
	DuplicateState   string `json:"duplicateState,omitempty" db:"duplicate_state"`
	ID               int64  `json:"id"`
	Title            string `json:"title"`
	Content          string `json:"content"`
}

func (s *sqliteDB) Notify(title, content string) {
	if _, err := s.db.Exec("INSERT INTO notifications (title, content) VALUES (?, ?)", title, content); err != nil {
		log.Error("save task notification: ", err)
	}
}

func (s *sqliteDB) RecentNotifications() ([]Notification, error) {
	items := []Notification{}
	err := s.db.Select(&items, `SELECT n.id,n.title,n.content,coalesce(r.state,'') AS duplicate_state,
		s.notification_id IS NOT NULL AS has_similar_images
		FROM notifications n LEFT JOIN duplicate_reports r ON r.notification_id=n.id
		LEFT JOIN similar_image_reports s ON s.notification_id=n.id ORDER BY n.id DESC`)
	return items, err
}
