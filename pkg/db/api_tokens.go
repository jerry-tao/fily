package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	APITokenPrefix = "fily_"
	TokenPermRead  = "read"
	TokenPermWrite = "write"
)

var (
	ErrTokenName       = errors.New("密钥名称须为 1 至 64 个字符，且不能包含控制字符")
	ErrTokenPermission = errors.New("密钥权限须为只读或读写")
	ErrTokenExpiry     = errors.New("有效期设置无效")
	ErrTokenNotFound   = errors.New("API 密钥不存在")
)

type APIToken struct {
	ID         int        `json:"id"`
	AccountID  int        `json:"-"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Permission string     `json:"permission"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

type AuthenticatedToken struct {
	Account *Account
	Token   *APIToken
}

func unixTimePtr(ts sql.NullInt64) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := time.Unix(ts.Int64, 0).UTC()
	return &t
}

func (s *AccountStore) CreateAPIToken(accountID int, name, permission string, expiresAt *time.Time) (*APIToken, string, error) {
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

	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, "", err
	}
	plain := APITokenPrefix + base64.RawURLEncoding.EncodeToString(secret[:])
	prefix := plain[:len(APITokenPrefix)+7]

	token := &APIToken{
		AccountID:  accountID,
		Name:       name,
		Prefix:     prefix,
		Permission: permission,
		ExpiresAt:  expCopy,
		CreatedAt:  now,
	}
	err := s.db.QueryRow(
		`INSERT INTO api_tokens (account_id, name, prefix, token_hash, permission, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		accountID, name, prefix, sessionHash(plain), permission, expUnix, now.Unix(),
	).Scan(&token.ID)
	if err != nil {
		return nil, "", err
	}
	return token, plain, nil
}

func (s *AccountStore) ListAPITokens(accountID int) ([]*APIToken, error) {
	rows, err := s.db.Query(
		`SELECT id, account_id, name, prefix, permission, expires_at, last_used_at, created_at, revoked_at
		 FROM api_tokens
		 WHERE account_id = ? AND revoked_at IS NULL
		 ORDER BY created_at DESC, id DESC`,
		accountID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokens := make([]*APIToken, 0)
	for rows.Next() {
		var t APIToken
		var createdAt int64
		var expiresAt, lastUsedAt, revokedAt sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.AccountID, &t.Name, &t.Prefix, &t.Permission,
			&expiresAt, &lastUsedAt, &createdAt, &revokedAt,
		); err != nil {
			return nil, err
		}
		t.CreatedAt = time.Unix(createdAt, 0).UTC()
		t.ExpiresAt = unixTimePtr(expiresAt)
		t.LastUsedAt = unixTimePtr(lastUsedAt)
		t.RevokedAt = unixTimePtr(revokedAt)
		tokens = append(tokens, &t)
	}
	return tokens, rows.Err()
}

func (s *AccountStore) AuthenticateAPIToken(plain string) (*AuthenticatedToken, error) {
	if !strings.HasPrefix(plain, APITokenPrefix) || len(plain) <= len(APITokenPrefix) {
		return nil, nil
	}
	var a Account
	var t APIToken
	var createdAt int64
	var expiresAt, lastUsedAt sql.NullInt64
	err := s.db.QueryRow(
		`SELECT a.id, a.username, a.is_admin,
		        t.id, t.account_id, t.name, t.prefix, t.permission, t.expires_at, t.last_used_at, t.created_at
		 FROM api_tokens t
		 JOIN accounts a ON a.id = t.account_id
		 WHERE t.token_hash = ?
		   AND t.revoked_at IS NULL
		   AND (t.expires_at IS NULL OR t.expires_at > unixepoch())`,
		sessionHash(plain),
	).Scan(
		&a.ID, &a.Username, &a.IsAdmin,
		&t.ID, &t.AccountID, &t.Name, &t.Prefix, &t.Permission, &expiresAt, &lastUsedAt, &createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.CreatedAt = time.Unix(createdAt, 0).UTC()
	t.ExpiresAt = unixTimePtr(expiresAt)
	t.LastUsedAt = unixTimePtr(lastUsedAt)
	return &AuthenticatedToken{Account: &a, Token: &t}, nil
}

func (s *AccountStore) TouchAPIToken(tokenID int, usedAt time.Time) error {
	ts := usedAt.UTC().Unix()
	_, err := s.db.Exec(
		`UPDATE api_tokens SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`,
		ts, tokenID, ts,
	)
	return err
}

func (s *AccountStore) RevokeAPIToken(accountID, tokenID int) error {
	res, err := s.db.Exec(
		`UPDATE api_tokens SET revoked_at = unixepoch() WHERE id = ? AND account_id = ? AND revoked_at IS NULL`,
		tokenID, accountID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrTokenNotFound
	}
	return nil
}
