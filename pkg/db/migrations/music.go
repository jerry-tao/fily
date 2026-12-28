package migrations

import "database/sql"

func init() {
	AddMigrations(2026121101, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_sources (
 bucket_id INTEGER NOT NULL REFERENCES buckets(id) ON DELETE CASCADE,
 path TEXT NOT NULL, PRIMARY KEY(bucket_id,path));
 CREATE TABLE IF NOT EXISTS music_index (
 file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
 version TEXT NOT NULL, metadata BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS music_collections (
 account_id INTEGER PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL, contents BLOB NOT NULL);`)
		return err
	})
}

// Keep the content generation independent of the derived metadata stamp.
// Invalidations must also survive a restart with the disk cache intact.
func init() {
	AddMigrations(2026121301, func(db *sql.DB) error {
		var exists bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('music_index') WHERE name='generation')").Scan(&exists); err != nil || exists {
			return err
		}
		_, err := db.Exec("ALTER TABLE music_index ADD COLUMN generation TEXT NOT NULL DEFAULT ''")
		return err
	})
}

func init() {
	AddMigrations(2026122601, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_scrape_state (
 track_id TEXT PRIMARY KEY,
 status TEXT NOT NULL,
 fingerprint TEXT NOT NULL,
 candidates TEXT NOT NULL DEFAULT '',
 error TEXT NOT NULL DEFAULT '',
 attempts INTEGER NOT NULL DEFAULT 0,
 retry_after TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS idx_music_scrape_status ON music_scrape_state(status);`)
		return err
	})
}

// Migrate from per-track auto-scrape states to album-folder granularity.
func init() {
	AddMigrations(2026122701, func(db *sql.DB) error {
		_, err := db.Exec(`DELETE FROM music_scrape_state WHERE status <> 'locked'`)
		return err
	})
}

// Persist artist alias mappings (multi-language / Traditional-Simplified / MBID merges).
func init() {
	AddMigrations(2026122702, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_artist_aliases (
 alias_key TEXT PRIMARY KEY,
 alias_name TEXT NOT NULL,
 canonical_name TEXT NOT NULL,
 mbid TEXT NOT NULL DEFAULT '',
 source TEXT NOT NULL DEFAULT 'manual',
 updated_at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS idx_music_artist_canonical ON music_artist_aliases(canonical_name);
 CREATE INDEX IF NOT EXISTS idx_music_artist_mbid ON music_artist_aliases(mbid);`)
		return err
	})
}

// Persist remote music scraper fetch & search responses locally to avoid repeated API calls and rate limits.
func init() {
	AddMigrations(2026122703, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_scrape_cache (
 cache_key TEXT PRIMARY KEY,
 kind TEXT NOT NULL,
 payload BLOB NOT NULL,
 expires_at TEXT NOT NULL,
 updated_at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS idx_music_scrape_cache_expires ON music_scrape_cache(expires_at);`)
		return err
	})
}

// Derived cover files live in the application cache. The mapping lets list
// requests serve them without probing the source bucket or parsing album.nfo.
func init() {
	AddMigrations(2026122801, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_cover_cache (
 file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
 cache_key TEXT NOT NULL,
 source_version TEXT NOT NULL,
 mime TEXT NOT NULL);`)
		return err
	})
}

func init() {
	AddMigrations(2026122802, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_artist_photos (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 kind TEXT NOT NULL CHECK(kind IN ('manual','commons')),
 artist_key TEXT NOT NULL COLLATE NOCASE,
 version TEXT NOT NULL,
 mime TEXT NOT NULL,
 image BLOB NOT NULL,
 source_url TEXT NOT NULL,
 credit TEXT NOT NULL,
 license_url TEXT NOT NULL,
 UNIQUE(kind,artist_key));`)
		return err
	})
}

func init() {
	AddMigrations(2026122803, func(db *sql.DB) error {
		_, err := db.Exec(`ALTER TABLE music_artist_photos ADD COLUMN artist_name TEXT NOT NULL COLLATE NOCASE DEFAULT '';
 CREATE INDEX idx_music_artist_photo_name ON music_artist_photos(kind,artist_name);`)
		return err
	})
}
