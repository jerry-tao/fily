package db

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

type Account struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
}

type AccountStore struct{ db sqlxDB }

func (s *sqliteDB) Accounts() *AccountStore { return &AccountStore{s.db} }

var (
	ErrSetupComplete = errors.New("已有账户，请登录")
	ErrCredentials   = errors.New("账户名或密码错误")
	ErrUsername      = errors.New("账户名须为 1 至 128 字节，且不能含冒号或控制字符")
	ErrPassword      = errors.New("密码须为 1 至 72 字节")
)

func (s *AccountStore) NeedsSetup() (bool, error) {
	var empty bool
	err := s.db.QueryRow(`SELECT NOT EXISTS (SELECT 1 FROM accounts)`).Scan(&empty)
	return empty, err
}

func (s *AccountStore) CreateFirstAdmin(username, password string) (*Account, error) {
	return s.CreateFirstAdminWithAddress(username, password, netip.AddrPort{})
}

// CreateFirstAdminWithAddress commits the first administrator and the optional
// desktop address together. A competing setup request cannot change either.
func (s *AccountStore) CreateFirstAdminWithAddress(username, password string, addr netip.AddrPort) (*Account, error) {
	empty, err := s.NeedsSetup()
	if err != nil {
		return nil, err
	}
	if !empty {
		return nil, ErrSetupComplete
	}
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 128 || strings.ContainsRune(username, ':') || strings.IndexFunc(username, unicode.IsControl) >= 0 {
		return nil, ErrUsername
	}
	if len(password) == 0 || len(password) > 72 {
		return nil, ErrPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// The conditional insert decides the winner even across concurrent connections.
	a := &Account{Username: username, IsAdmin: true}
	err = tx.QueryRow(`INSERT INTO accounts (username, password_hash, is_admin)
		SELECT ?, ?, 1 WHERE NOT EXISTS (SELECT 1 FROM accounts) RETURNING id`, username, string(hash)).Scan(&a.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSetupComplete
	}
	if err != nil {
		return nil, err
	}
	if addr.IsValid() {
		if _, err = tx.Exec(saveDesktopAddress, addr.String()); err != nil {
			return nil, err
		}
	}
	return a, tx.Commit()
}

const saveDesktopAddress = `INSERT INTO desktop_listener (id, address) VALUES (1, ?)
	ON CONFLICT(id) DO UPDATE SET address = excluded.address`

func (s *AccountStore) SaveDesktopAddress(addr netip.AddrPort) error {
	_, err := s.db.Exec(saveDesktopAddress, addr.String())
	return err
}

// DesktopAddress returns the zero value on a new installation or upgrade.
func (s *AccountStore) DesktopAddress() (netip.AddrPort, error) {
	var addr string
	err := s.db.QueryRow("SELECT address FROM desktop_listener WHERE id = 1").Scan(&addr)
	if errors.Is(err, sql.ErrNoRows) {
		return netip.AddrPort{}, nil
	}
	if err != nil {
		return netip.AddrPort{}, err
	}
	return netip.ParseAddrPort(addr)
}

func (s *AccountStore) Authenticate(username, password string) (*Account, error) {
	if len(password) == 0 || len(password) > 72 {
		return nil, ErrCredentials
	}
	var a Account
	var hash string
	err := s.db.QueryRow(`SELECT id, username, is_admin, password_hash FROM accounts WHERE username = ?`,
		strings.TrimSpace(username)).Scan(&a.ID, &a.Username, &a.IsAdmin, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCredentials
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, ErrCredentials
	}
	return &a, nil
}

func sessionHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *AccountStore) NewSession(accountID int, expires time.Time) (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	if _, err := s.db.Exec(`DELETE FROM account_sessions WHERE expires_at <= unixepoch()`); err != nil {
		return "", err
	}
	_, err := s.db.Exec(`INSERT INTO account_sessions (token_hash, account_id, expires_at) VALUES (?, ?, ?)`,
		sessionHash(token), accountID, expires.Unix())
	return token, err
}

func (s *AccountStore) SessionAccount(token string) (*Account, error) {
	var a Account
	err := s.db.QueryRow(`SELECT a.id, a.username, a.is_admin FROM accounts a
		JOIN account_sessions s ON s.account_id = a.id WHERE s.token_hash = ? AND s.expires_at > unixepoch()`,
		sessionHash(token)).Scan(&a.ID, &a.Username, &a.IsAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (s *AccountStore) EndSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM account_sessions WHERE token_hash = ?`, sessionHash(token))
	return err
}
