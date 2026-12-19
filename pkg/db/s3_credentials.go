package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const S3AccessKeyPrefix = "FILY"

var (
	ErrS3CredentialNotFound = errors.New("S3 密钥不存在")
)

type S3Credential struct {
	ID              int        `json:"id"`
	AccountID       int        `json:"-"`
	Name            string     `json:"name"`
	AccessKeyID     string     `json:"accessKeyId"`
	SecretAccessKey string     `json:"-"`
	Permission      string     `json:"permission"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	LastUsedAt      *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
}

type AuthenticatedS3Credential struct {
	Account    *Account
	Credential *S3Credential
}

var s3KeyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func (s *AccountStore) CreateS3Credential(accountID int, name, permission string, expiresAt *time.Time) (*S3Credential, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, "", ErrTokenName
	}
	if permission != TokenPermRead && permission != TokenPermWrite {
		return nil, "", ErrTokenPermission
	}
	now := time.Now().UTC().Truncate(time.Second)
	var expUnix any
	var expCopy *time.Time
	if expiresAt != nil {
		exp := expiresAt.UTC().Truncate(time.Second)
		if !exp.After(now) {
			return nil, "", ErrTokenExpiry
		}
		expUnix = exp.Unix()
		expCopy = &exp
	}

	var accessBuf [10]byte
	if _, err := rand.Read(accessBuf[:]); err != nil {
		return nil, "", err
	}
	accessKeyID := S3AccessKeyPrefix + s3KeyEncoding.EncodeToString(accessBuf[:])

	var secretBuf [30]byte
	if _, err := rand.Read(secretBuf[:]); err != nil {
		return nil, "", err
	}
	secretAccessKey := base64.RawURLEncoding.EncodeToString(secretBuf[:])

	cred := &S3Credential{
		AccountID:       accountID,
		Name:            name,
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
		Permission:      permission,
		ExpiresAt:       expCopy,
		CreatedAt:       now,
	}
	err := s.db.QueryRow(
		`INSERT INTO s3_credentials (account_id, name, access_key_id, secret_access_key, permission, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		accountID, name, accessKeyID, secretAccessKey, permission, expUnix, now.Unix(),
	).Scan(&cred.ID)
	if err != nil {
		return nil, "", err
	}
	return cred, secretAccessKey, nil
}

func (s *AccountStore) ListS3Credentials(accountID int) ([]*S3Credential, error) {
	rows, err := s.db.Query(
		`SELECT id, account_id, name, access_key_id, permission, expires_at, last_used_at, created_at, revoked_at
		 FROM s3_credentials
		 WHERE account_id = ? AND revoked_at IS NULL
		 ORDER BY created_at DESC, id DESC`,
		accountID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	creds := make([]*S3Credential, 0)
	for rows.Next() {
		var c S3Credential
		var createdAt int64
		var expiresAt, lastUsedAt, revokedAt sql.NullInt64
		if err := rows.Scan(
			&c.ID, &c.AccountID, &c.Name, &c.AccessKeyID, &c.Permission,
			&expiresAt, &lastUsedAt, &createdAt, &revokedAt,
		); err != nil {
			return nil, err
		}
		c.CreatedAt = time.Unix(createdAt, 0).UTC()
		c.ExpiresAt = unixTimePtr(expiresAt)
		c.LastUsedAt = unixTimePtr(lastUsedAt)
		c.RevokedAt = unixTimePtr(revokedAt)
		creds = append(creds, &c)
	}
	return creds, rows.Err()
}

func (s *AccountStore) AuthenticateS3Credential(accessKeyID string) (*AuthenticatedS3Credential, error) {
	accessKeyID = strings.TrimSpace(accessKeyID)
	if accessKeyID == "" {
		return nil, nil
	}
	var a Account
	var c S3Credential
	var createdAt int64
	var expiresAt, lastUsedAt sql.NullInt64
	err := s.db.QueryRow(
		`SELECT a.id, a.username, a.is_admin,
		        c.id, c.account_id, c.name, c.access_key_id, c.secret_access_key, c.permission, c.expires_at, c.last_used_at, c.created_at
		 FROM s3_credentials c
		 JOIN accounts a ON a.id = c.account_id
		 WHERE c.access_key_id = ?
		   AND c.revoked_at IS NULL
		   AND (c.expires_at IS NULL OR c.expires_at > unixepoch())`,
		accessKeyID,
	).Scan(
		&a.ID, &a.Username, &a.IsAdmin,
		&c.ID, &c.AccountID, &c.Name, &c.AccessKeyID, &c.SecretAccessKey, &c.Permission, &expiresAt, &lastUsedAt, &createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt = time.Unix(createdAt, 0).UTC()
	c.ExpiresAt = unixTimePtr(expiresAt)
	c.LastUsedAt = unixTimePtr(lastUsedAt)
	return &AuthenticatedS3Credential{Account: &a, Credential: &c}, nil
}

func (s *AccountStore) TouchS3Credential(credID int, usedAt time.Time) error {
	ts := usedAt.UTC().Unix()
	_, err := s.db.Exec(
		`UPDATE s3_credentials SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`,
		ts, credID, ts,
	)
	return err
}

func (s *AccountStore) RevokeS3Credential(accountID, credID int) error {
	res, err := s.db.Exec(
		`UPDATE s3_credentials SET revoked_at = unixepoch() WHERE id = ? AND account_id = ? AND revoked_at IS NULL`,
		credID, accountID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrS3CredentialNotFound
	}
	return nil
}
