package migrations

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
)

func TestAddMigrationsPanicsOnDuplicateTimestamp(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic on duplicate timestamp, but did not panic")
		}
	}()
	migrationsMap = make(map[int64]MigrationFunc)
	AddMigrations(1234567890, func(db *sql.DB) error { return nil })
	AddMigrations(1234567890, func(db *sql.DB) error { return nil })
}

func TestAddMigrationsAddsNewMigration(t *testing.T) {
	migrationsMap = make(map[int64]MigrationFunc)
	AddMigrations(1234567891, func(db *sql.DB) error { return nil })
	if _, ok := migrationsMap[1234567891]; !ok {
		t.Errorf("expected migration to be added, but it was not")
	}
}

func TestAddMigrationsHandlesMultipleMigrations(t *testing.T) {
	migrationsMap = make(map[int64]MigrationFunc)
	AddMigrations(1234567892, func(db *sql.DB) error { return nil })
	AddMigrations(1234567893, func(db *sql.DB) error { return nil })
	if len(migrationsMap) != 2 {
		t.Errorf("expected 2 migrations, but got %d", len(migrationsMap))
	}
}

func TestRunMigrationsReturnsErrorWhenQueryFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("an error '%s' was not expected when opening a stub database connection", err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT timestamp FROM migrations").WillReturnError(fmt.Errorf("query error"))

	err = RunMigrations(db)
	assert.Error(t, err)
}

func TestRunMigrationsReturnsErrorWhenScanFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("an error '%s' was not expected when opening a stub database connection", err)
	}
	defer db.Close()

	rows := sqlmock.NewRows([]string{"timestamp"}).AddRow("invalid")
	mock.ExpectQuery("SELECT timestamp FROM migrations").WillReturnRows(rows)

	err = RunMigrations(db)
	assert.Error(t, err)
}

func TestRunMigrationsAppliesNewMigrations(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("an error '%s' was not expected when opening a stub database connection", err)
	}
	defer db.Close()

	migrationsMap = map[int64]MigrationFunc{
		1234567890: func(db *sql.DB) error { return nil },
	}

	rows := sqlmock.NewRows([]string{"timestamp"})
	mock.ExpectQuery("SELECT timestamp FROM migrations").WillReturnRows(rows)
	mock.ExpectExec("INSERT INTO migrations").WithArgs(1234567890).WillReturnResult(sqlmock.NewResult(1, 1))

	err = RunMigrations(db)
	assert.NoError(t, err)
}

func TestRunMigrationsSkipsExistingMigrations(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("an error '%s' was not expected when opening a stub database connection", err)
	}
	defer db.Close()

	migrationsMap = map[int64]MigrationFunc{
		1234567890: func(db *sql.DB) error { return nil },
	}

	rows := sqlmock.NewRows([]string{"timestamp"}).AddRow(1234567890)
	mock.ExpectQuery("SELECT timestamp FROM migrations").WillReturnRows(rows)

	err = RunMigrations(db)
	assert.NoError(t, err)
}

func TestRunMigrationsReturnsErrorWhenApplyFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("an error '%s' was not expected when opening a stub database connection", err)
	}
	defer db.Close()

	migrationsMap = map[int64]MigrationFunc{
		1234567890: func(db *sql.DB) error { return fmt.Errorf("apply error") },
	}

	rows := sqlmock.NewRows([]string{"timestamp"})
	mock.ExpectQuery("SELECT timestamp FROM migrations").WillReturnRows(rows)

	err = RunMigrations(db)
	assert.Error(t, err)
}
