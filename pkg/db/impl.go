package db

import (
	"database/sql"
	"errors"
	"path/filepath"

	"github.com/jerry-tao/fily/pkg/db/migrations"
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

var _ Database = &sqliteDB{}

type sqliteDB struct {
	db sqlxDB
}

func (s *sqliteDB) Close() error {
	return s.db.Close()
}

func (s *sqliteDB) Debug() Database {
	if db, ok := s.db.(*sqlx.DB); ok {
		return &sqliteDB{
			db: &logDB{db},
		}
	}

	return s
}

func Initialize(root string) (Database, error) {
	var db *sqlx.DB
	var err error
	if root == ":memory:" {
		db, err = sqlx.Open("sqlite3", root)
	} else {
		db, err = sqlx.Open("sqlite3", filepath.Join(root, "fily.db"))
	}
	if err != nil {
		return nil, err
	}

	// todo this should always be true
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	if err != nil {
		return nil, err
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
