package db

import (
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"

	"github.com/jerry-tao/fily/pkg/db/migrations"
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

var _ Database = &sqliteDB{}

type sqliteDB struct {
	db           sqlxDB
	photoBuckets []int
}

func (s *sqliteDB) Close() error {
	return s.db.Close()
}

func (s *sqliteDB) Debug() Database {
	if db, ok := s.db.(*sqlx.DB); ok {
		return &sqliteDB{
			db:           &logDB{db},
			photoBuckets: s.photoBuckets,
		}
	}

	return s
}

func Initialize(root string) (Database, error) {
	dsn := ":memory:"
	if root != ":memory:" {
		path := &url.URL{Path: filepath.ToSlash(filepath.Join(root, "fily.db"))}
		dsn = "file:" + path.EscapedPath()
	}
	// Our explicit transactions write. Reserve the writer before reading so photo
	// indexing cannot invalidate the snapshot used to assign faces to people.
	db, err := sqlx.Open("sqlite3", dsn+"?_foreign_keys=on&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	if root == ":memory:" {
		db.SetMaxOpenConns(1)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS migrations (timestamp INTEGER PRIMARY KEY  NOT NULL  UNIQUE )`)
	if err != nil {
		return nil, err
	}

	if err = migrations.RunMigrations(db.DB); err != nil {
		return nil, err
	}

	d := sqliteDB{
		db: db,
	}

	return &d, nil
}

func wrapError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAlreadyExist
	}

	return err
}
