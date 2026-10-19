package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInitializeReturnsDatabaseInstance(t *testing.T) {
	os.MkdirAll("testdata", 0o755)
	defer os.RemoveAll("testdata")
	db, err := Initialize("testdata")
	assert.NoError(t, err)
	assert.NotNil(t, db)

	_, err = os.Stat(filepath.Join("testdata", "fily.db"))
	assert.NoError(t, err)
}

func initTestDatabase(t *testing.T) Database {
	db, err := Initialize(":memory:")
	assert.NoError(t, err)
	assert.NotNil(t, db)
	return db.Debug()
}
