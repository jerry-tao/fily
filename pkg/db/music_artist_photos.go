package db

import "context"

type MusicArtistPhoto struct {
	ID         int    `db:"id"`
	Kind       string `db:"kind"`
	Version    string `db:"version"`
	SourceURL  string `db:"source_url"`
	Credit     string `db:"credit"`
	LicenseURL string `db:"license_url"`
}

const artistPhotoColumns = "id,kind,version,source_url,credit,license_url"

const manualArtistPhotoKeys = `(artist_key=? OR artist_key IN (
	SELECT alias_name FROM music_artist_aliases WHERE canonical_name=?
))`

func (s *MusicStore) ManualArtistPhoto(ctx context.Context, name string) (MusicArtistPhoto, error) {
	var photo MusicArtistPhoto
	err := s.db.GetContext(ctx, &photo, "SELECT "+artistPhotoColumns+" FROM music_artist_photos WHERE kind='manual' AND "+manualArtistPhotoKeys+
		" ORDER BY (artist_key=?) DESC, id DESC LIMIT 1", name, name, name)
	return photo, err
}

func (s *MusicStore) OnlineArtistPhoto(ctx context.Context, key string) (MusicArtistPhoto, error) {
	var photo MusicArtistPhoto
	err := s.db.GetContext(ctx, &photo, "SELECT "+artistPhotoColumns+" FROM music_artist_photos WHERE kind='commons' AND artist_key=?", key)
	return photo, err
}

func (s *MusicStore) SaveArtistPhoto(ctx context.Context, key, mime string, image []byte, photo MusicArtistPhoto) (MusicArtistPhoto, error) {
	err := s.db.GetContext(ctx, &photo, `INSERT INTO music_artist_photos(kind,artist_key,version,mime,image,source_url,credit,license_url)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(kind,artist_key) DO UPDATE SET
 version=excluded.version,mime=excluded.mime,image=excluded.image,source_url=excluded.source_url,
 credit=excluded.credit,license_url=excluded.license_url RETURNING `+artistPhotoColumns,
		photo.Kind, key, photo.Version, mime, image, photo.SourceURL, photo.Credit, photo.LicenseURL)
	return photo, err
}

func (s *MusicStore) DeleteManualArtistPhoto(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM music_artist_photos WHERE kind='manual' AND "+manualArtistPhotoKeys, name, name)
	return err
}

func (s *MusicStore) ArtistPhotoImage(ctx context.Context, id int, version string) (mime string, image []byte, err error) {
	var row struct {
		MIME  string `db:"mime"`
		Image []byte `db:"image"`
	}
	err = s.db.GetContext(ctx, &row, "SELECT mime,image FROM music_artist_photos WHERE id=? AND version=?", id, version)
	return row.MIME, row.Image, err
}
