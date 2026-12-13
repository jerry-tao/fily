package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInitializeReturnsDatabaseInstance(t *testing.T) {
	root := t.TempDir()
	db, err := Initialize(root)
	assert.NoError(t, err)
	assert.NotNil(t, db)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })

	_, err = os.Stat(filepath.Join(root, "fily.db"))
	assert.NoError(t, err)
}

func initTestDatabase(t *testing.T) Database {
	db, err := Initialize(":memory:")
	assert.NoError(t, err)
	assert.NotNil(t, db)
	return db.Debug()
}
