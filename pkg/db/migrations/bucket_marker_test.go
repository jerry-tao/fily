package migrations

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBucketMarkerMigrationPreservesExpectedIdentityOnRetry(t *testing.T) {
	d, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer d.Close()
	require.NoError(t, migrate0(d))
	_, err = d.Exec("INSERT INTO buckets(name,location) VALUES ('A','/offline/a'), ('B','/offline/b')")
	require.NoError(t, err)
	require.NoError(t, migrateBucketMarker(d))
	var a, b string
	read := func() {
		require.NoError(t, d.QueryRow("SELECT a.marker_id,b.marker_id FROM buckets a, buckets b WHERE a.id=1 AND b.id=2").Scan(&a, &b))
	}
	read()
	require.Len(t, a, 32)
	require.Len(t, b, 32)
	require.NotEqual(t, a, b)
	first, second := a, b
	require.NoError(t, migrateBucketMarker(d))
	read()
	require.Equal(t, first, a)
	require.Equal(t, second, b)
}
