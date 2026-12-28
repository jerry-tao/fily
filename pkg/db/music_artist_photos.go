package db

import (
	"context"
	"database/sql"
)

type MusicArtistPhoto struct {
	ID         int    `db:"id"`
	Kind       string `db:"kind"`
	Version    string `db:"version"`
	SourceURL  string `db:"source_url"`
	Credit     string `db:"credit"`
	LicenseURL string `db:"license_url"`
}

const artistPhotoColumns = "id,kind,version,source_url,credit,license_url"

// OnlineArtistPhotoKind keeps the database value used by existing downloads.
const OnlineArtistPhotoKind = "commons"

const manualArtistPhotoKeys = `(artist_key=? OR artist_key IN (
	SELECT alias_name FROM music_artist_aliases WHERE canonical_name=?
))`

func (s *MusicStore) ManualArtistPhoto(ctx context.Context, name string) (MusicArtistPhoto, error) {
	var photo MusicArtistPhoto
	err := s.db.GetContext(ctx, &photo, "SELECT "+artistPhotoColumns+" FROM music_artist_photos WHERE kind='manual' AND "+manualArtistPhotoKeys+
		" ORDER BY (artist_key=?) DESC, id DESC LIMIT 1", name, name, name)
	return photo, err
}

func (s *MusicStore) ArtistPhotoAliases(ctx context.Context, name, aliasKey string) ([]MusicArtistAlias, error) {
	var aliases []MusicArtistAlias
	err := s.db.SelectContext(ctx, &aliases, `SELECT alias_name,canonical_name,mbid FROM music_artist_aliases
 WHERE canonical_name=COALESCE((SELECT canonical_name FROM music_artist_aliases WHERE alias_key=?),?)`, aliasKey, name)
	return aliases, err
}

func (s *MusicStore) OnlineArtistPhoto(ctx context.Context, key, name string) (MusicArtistPhoto, error) {
	prefix := "SELECT " + artistPhotoColumns + " FROM music_artist_photos WHERE kind=? AND "
	if key != "" {
		var photo MusicArtistPhoto
		err := s.db.GetContext(ctx, &photo, prefix+"artist_key=?", OnlineArtistPhotoKind, key)
		return photo, err
	}
	var matches []MusicArtistPhoto
	err := s.db.SelectContext(ctx, &matches, prefix+"(artist_name=? OR artist_key=?) LIMIT 2", OnlineArtistPhotoKind, name, "name:"+name)
	if err == nil && len(matches) == 1 {
		return matches[0], nil
	}
	if err == nil {
		err = sql.ErrNoRows
	}
	return MusicArtistPhoto{}, err
}

func (s *MusicStore) SaveArtistPhoto(ctx context.Context, key, name, mime string, image []byte, photo MusicArtistPhoto) (MusicArtistPhoto, error) {
	err := s.db.GetContext(ctx, &photo, `INSERT INTO music_artist_photos(kind,artist_key,artist_name,version,mime,image,source_url,credit,license_url)
 VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(kind,artist_key) DO UPDATE SET
 version=excluded.version,mime=excluded.mime,image=excluded.image,source_url=excluded.source_url,
 credit=excluded.credit,license_url=excluded.license_url,artist_name=excluded.artist_name RETURNING `+artistPhotoColumns,
		photo.Kind, key, name, photo.Version, mime, image, photo.SourceURL, photo.Credit, photo.LicenseURL)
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
