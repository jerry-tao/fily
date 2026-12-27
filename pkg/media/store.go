package media

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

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
	Virtual        bool   `json:"virtual,omitempty"`
	GeneratedTitle bool   `json:"generatedTitle,omitempty"`
	Poster         string `json:"poster,omitempty"`
	Backdrop       string `json:"backdrop,omitempty"`
	AddedAt        int64  `json:"addedAt,omitempty"`
}
type PlaybackProgress struct {
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	PlayedAt string  `json:"playedAt"`
}
type HistoryEntry struct {
	Item     Item    `json:"item"`
	Show     *Item   `json:"show,omitempty"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	PlayedAt string  `json:"playedAt"`
}
type Home struct {
	History []HistoryEntry `json:"history"`
	Recent  []Item         `json:"recent"`
}
type Detail struct {
	Item     Item              `json:"item"`
	Source   Source            `json:"source"`
	Show     *Item             `json:"show,omitempty"`
	Children []Item            `json:"children,omitempty"`
	History  *PlaybackProgress `json:"history,omitempty"`
	Parsed   *ParsedMedia      `json:"parsed,omitempty"`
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
 scope TEXT NOT NULL,kind TEXT NOT NULL,title TEXT NOT NULL,original TEXT NOT NULL,path TEXT NOT NULL,show_id TEXT NOT NULL,data TEXT NOT NULL,added_at INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX IF NOT EXISTS media_scope ON items(source,scope);
 CREATE INDEX IF NOT EXISTS media_shows ON items(show_id);
 CREATE INDEX IF NOT EXISTS media_counts ON items(source,kind);
 CREATE INDEX IF NOT EXISTS media_catalog ON items(kind,title);
 CREATE TABLE IF NOT EXISTS issues(source INTEGER NOT NULL REFERENCES sources ON DELETE CASCADE,scope TEXT NOT NULL,path TEXT NOT NULL,reason TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS media_issues_scope ON issues(source,scope);
 CREATE TABLE IF NOT EXISTS posters(item TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,path TEXT NOT NULL,modified INTEGER NOT NULL,size INTEGER NOT NULL,jpeg BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS playback_history(account_id INTEGER NOT NULL DEFAULT 0,item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
 position REAL NOT NULL DEFAULT 0,duration REAL NOT NULL DEFAULT 0,played_at TEXT NOT NULL,PRIMARY KEY(account_id,item_id));
 CREATE INDEX IF NOT EXISTS media_history_recent ON playback_history(account_id,played_at DESC);
 CREATE TABLE IF NOT EXISTS scrape_state(item_id TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
 status TEXT NOT NULL,fingerprint TEXT NOT NULL,candidates TEXT NOT NULL DEFAULT '',error TEXT NOT NULL DEFAULT '',
 attempts INTEGER NOT NULL DEFAULT 0,retry_after TEXT NOT NULL DEFAULT '',updated_at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS media_scrape_status ON scrape_state(status);`)
	if err != nil {
		d.Close()
		return nil, err
	}
	if err = ensureItemAddedAtColumn(d); err != nil {
		d.Close()
		return nil, err
	}
	if _, err = d.Exec(`CREATE INDEX IF NOT EXISTS media_recent ON items(kind,added_at DESC,id);`); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func ensureItemAddedAtColumn(d *sql.DB) error {
	rows, err := d.Query("PRAGMA table_info(items)")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == "added_at" {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = d.Exec("ALTER TABLE items ADD COLUMN added_at INTEGER NOT NULL DEFAULT 0")
	return err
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
// CatalogQuery specifies filtering, sorting, and pagination for media catalog browsing.
type CatalogQuery struct {
	Kind     string
	Search   string
	Sort     string
	Genre    string
	Year     string
	SourceID int
	Offset   int
}

// CatalogFacets returns distinct genres and years available for a media kind.
type CatalogFacets struct {
	Genres []string `json:"genres"`
	Years  []string `json:"years"`
}

func (s *Service) Catalog(kind, search string, offset int) ([]Item, error) {
	return s.CatalogPage(CatalogQuery{Kind: kind, Search: search, Offset: offset})
}

func (s *Service) CatalogPage(q CatalogQuery) ([]Item, error) {
	if q.Kind != "movie" && q.Kind != "show" {
		return nil, errors.New("媒体类型无效")
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	clauses := []string{"kind=?"}
	args := []any{q.Kind}

	search := strings.TrimSpace(q.Search)
	if search != "" {
		clauses = append(clauses, `(instr(lower(title),lower(?)) OR instr(lower(original),lower(?)) OR instr(lower(path),lower(?)) OR (kind='show' AND EXISTS(
 SELECT 1 FROM items e WHERE e.show_id=items.id AND e.kind='episode' AND
 (instr(lower(e.path),lower(?)) OR instr(lower(e.title),lower(?))))))`)
		args = append(args, search, search, search, search, search)
	}
	if genre := strings.TrimSpace(q.Genre); genre != "" {
		clauses = append(clauses, `EXISTS (SELECT 1 FROM json_each(COALESCE(json_extract(data,'$.genres'),'[]')) WHERE lower(CAST(value AS TEXT))=lower(?))`)
		args = append(args, genre)
	}
	if year := strings.TrimSpace(q.Year); year != "" {
		if year == "unknown" {
			clauses = append(clauses, `COALESCE(trim(json_extract(data,'$.year')),'')=''`)
		} else {
			clauses = append(clauses, `trim(COALESCE(json_extract(data,'$.year'),''))=?`)
			args = append(args, year)
		}
	}
	if q.SourceID > 0 {
		clauses = append(clauses, `source=?`)
		args = append(args, q.SourceID)
	}

	var orderBy string
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "title_desc":
		orderBy = `title COLLATE NOCASE DESC, id DESC`
	case "added_desc":
		orderBy = `added_at DESC, title COLLATE NOCASE ASC, id ASC`
	case "year_desc":
		orderBy = `CASE WHEN COALESCE(trim(json_extract(data,'$.year')),'')='' THEN 1 ELSE 0 END, trim(json_extract(data,'$.year')) DESC, title COLLATE NOCASE ASC, id ASC`
	case "year_asc":
		orderBy = `CASE WHEN COALESCE(trim(json_extract(data,'$.year')),'')='' THEN 1 ELSE 0 END, trim(json_extract(data,'$.year')) ASC, title COLLATE NOCASE ASC, id ASC`
	case "rating_desc":
		orderBy = `CASE WHEN CAST(COALESCE(NULLIF(trim(json_extract(data,'$.rating')),''),'0') AS REAL) <= 0 THEN 1 ELSE 0 END, CAST(COALESCE(NULLIF(trim(json_extract(data,'$.rating')),''),'0') AS REAL) DESC, title COLLATE NOCASE ASC, id ASC`
	default:
		orderBy = `title COLLATE NOCASE ASC, id ASC`
	}

	args = append(args, q.Offset)
	sqlQuery := `SELECT data FROM items WHERE ` + strings.Join(clauses, " AND ") + ` ORDER BY ` + orderBy + ` LIMIT 61 OFFSET ?`
	return s.items(sqlQuery, args...)
}

func (s *Service) Facets(kind string) (CatalogFacets, error) {
	if kind != "movie" && kind != "show" {
		return CatalogFacets{}, errors.New("媒体类型无效")
	}
	out := CatalogFacets{Genres: []string{}, Years: []string{}}
	rows, err := s.db.Query(`SELECT DISTINCT trim(CAST(je.value AS TEXT)) AS g
 FROM items, json_each(COALESCE(json_extract(items.data,'$.genres'),'[]')) je
 WHERE items.kind=? AND trim(CAST(je.value AS TEXT))<>''`, kind)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return out, err
		}
		out.Genres = append(out.Genres, g)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	sort.Slice(out.Genres, func(i, j int) bool {
		return strings.ToLower(out.Genres[i]) < strings.ToLower(out.Genres[j])
	})

	yRows, err := s.db.Query(`SELECT DISTINCT trim(COALESCE(json_extract(data,'$.year'),'')) AS y
 FROM items WHERE kind=? AND trim(COALESCE(json_extract(data,'$.year'),''))<>''`, kind)
	if err != nil {
		return out, err
	}
	defer yRows.Close()
	for yRows.Next() {
		var y string
		if err := yRows.Scan(&y); err != nil {
			return out, err
		}
		out.Years = append(out.Years, y)
	}
	if err := yRows.Err(); err != nil {
		return out, err
	}
	sort.Slice(out.Years, func(i, j int) bool {
		return out.Years[i] > out.Years[j]
	})
	return out, nil
}
func (s *Service) item(id string) (Item, error) {
	return readItem(s.db.QueryRow("SELECT data FROM items WHERE id=?", id))
}
func (s *Service) Detail(id string) (Detail, error) {
	return s.DetailForAccount(id, 0)
}
func (s *Service) DetailForAccount(id string, accountID int) (Detail, error) {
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
		if err != nil {
			return d, err
		}
	}
	if d.Item.Kind == "movie" || d.Item.Kind == "episode" {
		var p PlaybackProgress
		err = s.db.QueryRow(`SELECT position,duration,played_at FROM playback_history WHERE account_id=? AND item_id=?`, accountID, d.Item.ID).Scan(&p.Position, &p.Duration, &p.PlayedAt)
		if err == nil {
			d.History = &p
		} else if !errors.Is(err, sql.ErrNoRows) {
			return d, err
		}
	}
	parsed := ParseItemForScrape(d.Item, d.Show, d.Source)
	d.Parsed = &parsed
	return d, nil
}
func sanitizeSeconds(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}
var ErrNotPlayable = errors.New("只能记录电影或剧集的播放进度")

func (s *Service) RecordPlayback(accountID int, itemID string, position, duration float64) error {
	item, err := s.item(itemID)
	if err != nil {
		return err
	}
	if item.Kind != "movie" && item.Kind != "episode" {
		return ErrNotPlayable
	}
	pos := sanitizeSeconds(position)
	dur := sanitizeSeconds(duration)
	if dur > 0 && pos > dur {
		pos = dur
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.Exec(`INSERT INTO playback_history(account_id,item_id,position,duration,played_at) VALUES(?,?,?,?,?)
 ON CONFLICT(account_id,item_id) DO UPDATE SET position=excluded.position,duration=excluded.duration,played_at=excluded.played_at`,
		accountID, itemID, pos, dur, now)
	return err
}
func (s *Service) History(accountID int, limit int) ([]HistoryEntry, error) {
	if limit <= 0 {
		limit = 12
	}
	rows, err := s.db.Query(`WITH ranked AS (
 SELECT h.item_id,h.position,h.duration,h.played_at,i.data,i.show_id,
  ROW_NUMBER() OVER (PARTITION BY CASE WHEN i.show_id<>'' THEN i.show_id ELSE i.id END ORDER BY h.played_at DESC,h.item_id) AS rn
 FROM playback_history h
 JOIN items i ON i.id=h.item_id
 WHERE h.account_id=?
)
SELECT r.data,COALESCE(s.data,''),r.position,r.duration,r.played_at
FROM ranked r
LEFT JOIN items s ON s.id=r.show_id AND r.show_id<>''
WHERE r.rn=1
ORDER BY r.played_at DESC,r.item_id
LIMIT ?`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var itemData, showData string
		var entry HistoryEntry
		if err := rows.Scan(&itemData, &showData, &entry.Position, &entry.Duration, &entry.PlayedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(itemData), &entry.Item); err != nil {
			return nil, err
		}
		if showData != "" {
			var show Item
			if err := json.Unmarshal([]byte(showData), &show); err != nil {
				return nil, err
			}
			entry.Show = &show
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}
func (s *Service) Recent(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 18
	}
	return s.items(`SELECT data FROM items WHERE kind IN ('movie','show') ORDER BY added_at DESC,rowid DESC LIMIT ?`, limit)
}
func (s *Service) Home(accountID int) (Home, error) {
	history, err := s.History(accountID, 12)
	if err != nil {
		return Home{}, err
	}
	recent, err := s.Recent(18)
	if err != nil {
		return Home{}, err
	}
	return Home{History: history, Recent: recent}, nil
}
