package http

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/synced"
)

const (
	catalogPageSize = 50
	catalogLifetime = 10 * time.Minute
)

// Keep the authenticated manifest in memory for browsing, without retaining
// the recovery key or re-reading the backup for each search.
type backupCatalog struct {
	source  string
	index   *synced.Index
	expires time.Time
}

type catalogRequest struct {
	Source string  `json:"source"`
	Key    *string `json:"key,omitempty"`
	Token  string  `json:"token"`
	Folder string  `json:"folder"`
	Query  string  `json:"query"`
	Offset int     `json:"offset"`
}

type catalogEntry struct {
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

type catalogPage struct {
	ExpiresIn int            `json:"expiresIn"`
	PageSize  int            `json:"pageSize"`
	Token     string         `json:"token"`
	Time      time.Time      `json:"time"`
	Entries   []catalogEntry `json:"entries"`
	Total     int            `json:"total"`
}

func (s *APIService) backupIndex(w http.ResponseWriter, r *http.Request) {
	account, ok := decryptAccount(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodDelete {
		s.indexes.Delete(decryptToken{account, r.URL.Query().Get("token")})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var input catalogRequest
	if !decryptJSON(w, r, &input) {
		return
	}
	if input.Offset < 0 {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	id := decryptToken{account, input.Token}
	var catalog *backupCatalog
	var err error
	if id.token == "" {
		if s.policy != nil {
			if _, err := s.policy.CheckPath(input.Source); err != nil {
				ErrorResponse(pathNotAllowedError(), w)
				return
			}
		}
		catalog, err = readCatalog(input)
	} else {
		catalog, err = s.getCatalog(id)
	}
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	if id.token == "" {
		id.token, err = newDecryptToken()
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		s.indexes.Store(id, catalog)
		time.AfterFunc(time.Until(catalog.expires), func() { s.indexes.Delete(id) })
	}
	page := catalog.page(input)
	page.Token = id.token
	page.ExpiresIn = int(time.Until(catalog.expires).Seconds())
	JSONResponse(page, w)
}

func readCatalog(input catalogRequest) (*backupCatalog, error) {
	if !filepath.IsAbs(input.Source) {
		return nil, NewHTTPError(400, 400, "请选择服务器上的备份目录。")
	}
	service, err := recoveryService(input.Key)
	if err != nil {
		return nil, err
	}
	index, err := service.ReadIndex(input.Source)
	if errors.Is(err, os.ErrNotExist) {
		return nil, NewHTTPError(400, 400, "找不到备份索引，请选择包含 .sync 的备份根目录。")
	}
	if err != nil {
		return nil, NewHTTPError(400, 400, "无法读取目录，请检查备份密钥、索引完整性和读取权限。")
	}
	return &backupCatalog{source: input.Source, index: index, expires: time.Now().Add(catalogLifetime)}, nil
}

func (s *APIService) getCatalog(id decryptToken) (*backupCatalog, error) {
	if value, ok := s.indexes.Load(id); ok {
		catalog := value.(*backupCatalog)
		if time.Now().Before(catalog.expires) {
			return catalog, nil
		}
	}
	return nil, NewHTTPError(410, 410, "目录已过期，请重新读取目录。")
}

func (c *backupCatalog) page(input catalogRequest) catalogPage {
	page := catalogPage{PageSize: catalogPageSize, Time: c.index.Time, Entries: []catalogEntry{}}
	prefix := input.Folder
	if prefix != "" {
		prefix += "/"
	}
	query := strings.ToLower(strings.TrimSpace(input.Query))
	for _, item := range c.index.Items {
		if query != "" {
			if !strings.Contains(strings.ToLower(item.Path), query) {
				continue
			}
		} else if child, ok := strings.CutPrefix(item.Path, prefix); !ok || strings.Contains(child, "/") {
			continue
		}
		if page.Total >= input.Offset && len(page.Entries) < catalogPageSize {
			page.Entries = append(page.Entries, catalogEntry{
				Path: item.Path, IsDir: item.IsDir, Size: item.Size, ModTime: item.ModTime,
			})
		}
		page.Total++
	}
	return page
}
