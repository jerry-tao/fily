package media

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

type Source struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	BucketID int    `json:"bucketId"`
	Path     string `json:"path"` // Absolute for a mount, relative to the bucket otherwise.
	identity string
	LastScan string `json:"lastScan"`
	State    string `json:"state"`
	Message  string `json:"message,omitempty"`
	Count    int    `json:"count"`
}

type Issue struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type Actor struct {
	Name string `xml:"name" json:"name"`
	Role string `xml:"role" json:"role,omitempty"`
}
type Metadata struct {
	Title       string            `json:"title"`
	Original    string            `json:"original,omitempty"`
	Year        string            `json:"year,omitempty"`
	Plot        string            `json:"plot,omitempty"`
	Rating      string            `json:"rating,omitempty"`
	Aired       string            `json:"aired,omitempty"`
	Genres      []string          `json:"genres,omitempty"`
	Directors   []string          `json:"directors,omitempty"`
	Actors      []Actor           `json:"actors,omitempty"`
	ExternalIDs map[string]string `json:"externalIds,omitempty"`
}
type Item struct {
	Metadata
	ID             string `json:"id"`
	SourceID       int    `json:"sourceId"`
	Kind           string `json:"kind"`
	Path           string `json:"path"`
	ShowID         string `json:"showId,omitempty"`
	Season         int    `json:"season"`
	Episode        int    `json:"episode"`
	EndEpisode     int    `json:"endEpisode,omitempty"`
	NFO            string `json:"nfo,omitempty"`
	GeneratedTitle bool   `json:"generatedTitle,omitempty"`
	Poster         string `json:"poster,omitempty"`
	Backdrop       string `json:"backdrop,omitempty"`
}
type Detail struct {
	Item     Item   `json:"item"`
	Source   Source `json:"source"`
	Show     *Item  `json:"show,omitempty"`
	Children []Item `json:"children,omitempty"`
}

func openCatalog(root string) (*sql.DB, error) {
	u := url.URL{Path: filepath.ToSlash(filepath.Join(root, "media.db"))}
	d, err := sql.Open("sqlite3", "file:"+u.EscapedPath()+"?_foreign_keys=on&_busy_timeout=5000&_journal_mode=WAL")
	if err != nil {
		return nil, err
	}
	_, err = d.Exec(`CREATE TABLE IF NOT EXISTS sources(
 id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL,kind TEXT NOT NULL,bucket INTEGER NOT NULL,path TEXT NOT NULL,
 identity TEXT NOT NULL,scanned TEXT NOT NULL DEFAULT '',state TEXT NOT NULL DEFAULT 'pending',message TEXT NOT NULL DEFAULT '');
 CREATE TABLE IF NOT EXISTS items(id TEXT PRIMARY KEY,source INTEGER NOT NULL REFERENCES sources ON DELETE CASCADE,
 scope TEXT NOT NULL,kind TEXT NOT NULL,title TEXT NOT NULL,original TEXT NOT NULL,path TEXT NOT NULL,show_id TEXT NOT NULL,data TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS media_scope ON items(source,scope);
 CREATE INDEX IF NOT EXISTS media_shows ON items(show_id);
 CREATE INDEX IF NOT EXISTS media_counts ON items(source,kind);
 CREATE INDEX IF NOT EXISTS media_catalog ON items(kind,title);
 CREATE TABLE IF NOT EXISTS issues(source INTEGER NOT NULL REFERENCES sources ON DELETE CASCADE,scope TEXT NOT NULL,path TEXT NOT NULL,reason TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS media_issues_scope ON issues(source,scope);
 CREATE TABLE IF NOT EXISTS posters(item TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,path TEXT NOT NULL,modified INTEGER NOT NULL,size INTEGER NOT NULL,jpeg BLOB NOT NULL);`)
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

const sourceFields = `SELECT id,name,kind,bucket,path,identity,scanned,state,message,
 (SELECT count(*) FROM items WHERE source=sources.id AND kind IN ('movie','episode')) FROM sources`

type scanner interface{ Scan(...any) error }

func readSource(row scanner) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.Name, &s.Kind, &s.BucketID, &s.Path, &s.identity, &s.LastScan, &s.State, &s.Message, &s.Count)
	return s, err
}
func (s *Service) source(id int) (Source, error) {
	return readSource(s.db.QueryRow(sourceFields+" WHERE id=?", id))
}
func (s *Service) Sources() (sources []Source, err error) {
	rows, err := s.db.Query(sourceFields + " ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources = []Source{}
	for rows.Next() {
		v, err := readSource(rows)
		if err != nil {
			return nil, err
		}
		sources = append(sources, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range sources {
		src := &sources[i]
		if src.ID == s.activeID {
			src.State, src.Message = "scanning", ""
		} else if _, queued := s.pending[src.ID]; queued {
			src.State, src.Message = "pending", ""
		}
	}
	return sources, nil
}
func (s *Service) Issues(id int) ([]Issue, error) {
	rows, err := s.db.Query("SELECT path,reason FROM issues WHERE source=? ORDER BY path,reason", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Issue{}
	for rows.Next() {
		var v Issue
		if err := rows.Scan(&v.Path, &v.Reason); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func readItem(row scanner) (Item, error) {
	var payload string
	var v Item
	if err := row.Scan(&payload); err != nil {
		return v, err
	}
	err := json.Unmarshal([]byte(payload), &v)
	return v, err
}
func (s *Service) items(query string, args ...any) ([]Item, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		v, err := readItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Service) Catalog(kind, search string, offset int) ([]Item, error) {
	if kind != "movie" && kind != "show" {
		return nil, errors.New("媒体类型无效")
	}
	return s.items(`SELECT data FROM items WHERE kind=? AND (instr(lower(title),lower(?)) OR instr(lower(original),lower(?)) OR instr(lower(path),lower(?)) OR ?='' OR (kind='show' AND EXISTS(
 SELECT 1 FROM items e WHERE e.show_id=items.id AND e.kind='episode' AND
 (instr(lower(e.path),lower(?)) OR instr(lower(e.title),lower(?))))))
 ORDER BY title COLLATE NOCASE,id LIMIT 61 OFFSET ?`, kind, search, search, search, search, search, search, offset)
}
func (s *Service) item(id string) (Item, error) {
	return readItem(s.db.QueryRow("SELECT data FROM items WHERE id=?", id))
}
func (s *Service) Detail(id string) (Detail, error) {
	var d Detail
	var err error
	d.Item, err = s.item(id)
	if err != nil {
		return d, err
	}
	d.Source, err = s.source(d.Item.SourceID)
	if err != nil {
		return d, err
	}
	showID := d.Item.ShowID
	if d.Item.Kind == "show" {
		showID = d.Item.ID
	} else if showID != "" {
		show, err := s.item(showID)
		if err != nil {
			return d, err
		}
		d.Show = &show
	}
	if showID != "" {
		d.Children, err = s.items(`SELECT data FROM items WHERE show_id=? ORDER BY json_extract(data,'$.season'),kind DESC,json_extract(data,'$.episode'),path`, showID)
	}
	return d, err
}
