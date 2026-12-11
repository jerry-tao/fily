package migrations

import (
	"database/sql"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
)

func TestPeopleMigrationPreservesLegacyIDsAndPhotoCleanup(t *testing.T) {
	d, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	require.NoError(t, err)
	defer d.Close()
	d.SetMaxOpenConns(1)
	require.NoError(t, migrate0(d))
	require.NoError(t, migratePhotoCleanup(d))
	_, err = d.Exec(`INSERT INTO photos(id,video,live) VALUES(13,0,0);
 INSERT INTO faces(id,name) VALUES(41,'已命名');
 INSERT INTO face_recognition(id,face_id,photo_id,left,right,top,bottom) VALUES(57,41,13,1,11,2,12)`)
	require.NoError(t, err)
	require.NoError(t, migratePeople(d))
	require.NoError(t, migratePeople(d))
	var id int
	var name string
	require.NoError(t, d.QueryRow("SELECT r.id,f.name FROM face_recognition r JOIN faces f ON f.id=r.face_id").Scan(&id, &name))
	require.Equal(t, 57, id)
	require.Equal(t, "已命名", name)
	_, err = d.Exec(`INSERT INTO face_features(id,model,score) VALUES(57,'legacy',1);
 INSERT INTO face_scans(photo_id,model) VALUES(13,'legacy');
 INSERT INTO face_exclusions VALUES(57,41);
 INSERT INTO face_recognition(face_id,photo_id) VALUES(NULL,13);
 DELETE FROM photos WHERE id=13`)
	require.NoError(t, err)
	for _, table := range []string{"face_recognition", "face_features", "face_scans", "face_exclusions"} {
		require.NoError(t, d.QueryRow("SELECT count(*) FROM "+table).Scan(&id))
		require.Zero(t, id, table)
	}
}
