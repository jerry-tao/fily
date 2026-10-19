package migrations

import (
	"database/sql"
	"sort"
)

type MigrationFunc func(db *sql.DB) error

type Migration struct {
	Timestamp int64
	F         MigrationFunc
}

func (m *Migration) Apply(db *sql.DB) error {
	return m.F(db)
}

var migrationsMap = make(map[int64]MigrationFunc)

func AddMigrations(timestamp int64, f MigrationFunc) {
	if _, ok := migrationsMap[timestamp]; ok {
		// We force a panic here. This is a developer error and should be fixed.
		panic("duplicate migration timestamp")
	}
	migrationsMap[timestamp] = f
}

func migrations() []Migration {
	migrationSlice := make([]Migration, 0, len(migrationsMap))
	for t, f := range migrationsMap {
		migrationSlice = append(migrationSlice, Migration{Timestamp: t, F: f})
	}

	sort.Slice(migrationSlice, func(i, j int) bool {
		return migrationSlice[i].Timestamp < migrationSlice[j].Timestamp
	})

	return migrationSlice
}

func RunMigrations(db *sql.DB) error {
	rows, err := db.Query(`SELECT timestamp FROM migrations`)
	if err != nil {
		return err
	}

	defer rows.Close()

	timestamps := map[int64]bool{}

	for rows.Next() {
		var timestamp int64
		err = rows.Scan(&timestamp)
		if err != nil {
			return err
		}
		timestamps[timestamp] = true
	}

	if err = rows.Err(); err != nil {
		return err // Error encountered during iteration over rows
	}

	for _, migration := range migrations() {
		if _, ok := timestamps[migration.Timestamp]; !ok {
			err = migration.Apply(db)
			if err != nil {
				return err
			}

			if _, err = db.Exec(`INSERT INTO migrations (timestamp) VALUES (?)`, migration.Timestamp); err != nil {
				return err
			}
		}
	}

	return nil
}
