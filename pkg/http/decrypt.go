package http

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/synced"
)

const downloadLifetime = 10 * time.Minute

type decryptRequest struct {
	Source     string  `json:"source"`
	Key        *string `json:"key,omitempty"` // Omit to use the server key.
	IndexToken string  `json:"indexToken,omitempty"`
	Path       string  `json:"path,omitempty"`
}

type decryptResult struct {
	Token     string `json:"token"`
	Name      string `json:"name"`
	Files     int    `json:"files"`
	Size      int64  `json:"size"`
	ExpiresIn int    `json:"expiresIn"`
}

type decryptToken struct {
	account int
	token   string
}

type temporaryDownload struct {
	decryptResult
	file    *os.File
	archive bool
	expires time.Time
}

func decryptAccount(w http.ResponseWriter, r *http.Request) (int, bool) {
	w.Header().Set("Cache-Control", "no-store")
	account, ok := r.Context().Value(accountContextKey{}).(int)
	if !ok {
		ErrorResponse(NewHTTPError(401, 401, "请先登录 Fily"), w)
	}
	return account, ok
}

func decryptJSON(w http.ResponseWriter, r *http.Request, input any) bool {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		ErrorResponse(NewHTTPError(415, 415, "请求须使用 JSON 格式。"), w)
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
	if err != nil || json.Unmarshal(body, input) != nil {
		ErrorResponse(ErrInvalidParam, w)
		return false
	}
	return true
}

func recoveryService(override *string) (*synced.Service, error) {
	var key string
	if override != nil {
		key = *override
	} else {
		var err error
		key, err = settings.SyncKey()
		if err != nil {
			return nil, err
		}
		if key == "" {
			return nil, NewHTTPError(409, 409, "尚未配置全局密钥，请使用备份时的恢复密钥。")
		}
	}
	service, err := synced.NewService(&synced.Config{Encrypt: synced.EncryptConfig{Key: key}})
	if err != nil {
		return nil, NewHTTPError(400, 400, "恢复密钥格式无效，请检查 Base64 密钥或密钥文件。")
	}
	return service, nil
}

type decryptSource struct {
	path   string
	item   *synced.IndexItem
	upload io.Reader
}

func (s *APIService) decryptBackup(w http.ResponseWriter, r *http.Request) {
	account, ok := decryptAccount(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		s.downloadDecrypted(w, decryptToken{account, r.URL.Query().Get("token")})
		return
	}
	var input decryptRequest
	if !decryptJSON(w, r, &input) {
		return
	}
	src := decryptSource{path: input.Source}
	if input.IndexToken != "" {
		catalog, err := s.getCatalog(decryptToken{account, input.IndexToken})
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		item, found := catalog.index.IndexPath(input.Path)
		if !found || item.IsDir || input.Source != "" {
			ErrorResponse(NewHTTPError(400, 400, "请从已读取的目录中选择一个文件。"), w)
			return
		}
		src = decryptSource{path: catalog.source, item: item}
	} else if input.Path != "" || !filepath.IsAbs(input.Source) {
		ErrorResponse(NewHTTPError(400, 400, "请选择服务器上的备份，或输入绝对路径。"), w)
		return
	} else if s.policy != nil {
		if _, err := s.policy.CheckPath(input.Source); err != nil {
			ErrorResponse(pathNotAllowedError(), w)
			return
		}
	}
	s.startDownload(w, r, account, src, input.Key)
}

// The optional key precedes the file so the body can be decrypted as it arrives.
func (s *APIService) decryptUpload(w http.ResponseWriter, r *http.Request) {
	account, ok := decryptAccount(w, r)
	if !ok {
		return
	}
	reader, err := r.MultipartReader()
	if err != nil {
		ErrorResponse(NewHTTPError(400, 400, "请选择要上传的加密文件。"), w)
		return
	}
	part, err := reader.NextPart()
	var key *string
	if err == nil && part.FormName() == "key" {
		raw, readErr := io.ReadAll(io.LimitReader(part, 513))
		if readErr != nil || len(raw) > 512 {
			ErrorResponse(NewHTTPError(400, 400, "恢复密钥格式无效。"), w)
			return
		}
		value := strings.TrimSpace(string(raw))
		key = &value
		part, err = reader.NextPart()
	}
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		ErrorResponse(NewHTTPError(400, 400, "请选择要上传的加密文件。"), w)
		return
	}
	s.startDownload(w, r, account, decryptSource{upload: part}, key)
}

func (s *APIService) startDownload(w http.ResponseWriter, r *http.Request, account int, src decryptSource, key *string) {
	service, err := recoveryService(key)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	download, err := prepareDownload(r.Context(), service, src)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	s.keepDownload(account, download)
	jsonResponse(http.StatusCreated, download.decryptResult, w)
}

func (s *APIService) keepDownload(account int, download *temporaryDownload) {
	id := decryptToken{account, download.Token}
	s.downloads.Store(id, download)
	time.AfterFunc(time.Until(download.expires), func() {
		if pending, ok := s.downloads.LoadAndDelete(id); ok {
			pending.(*temporaryDownload).file.Close()
		}
	})
}

// A single request claims the file. Expiration cannot interrupt an active transfer.
func (s *APIService) downloadDecrypted(w http.ResponseWriter, id decryptToken) {
	value, ok := s.downloads.LoadAndDelete(id)
	if !ok {
		ErrorResponse(NewHTTPError(410, 410, "下载链接已使用或已过期，请重新解密。"), w)
		return
	}
	d := value.(*temporaryDownload)
	defer d.file.Close()
	if !time.Now().Before(d.expires) {
		ErrorResponse(NewHTTPError(410, 410, "下载链接已过期，请重新解密。"), w)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/octet-stream")
	if d.archive {
		w.Header().Set("Content-Type", "application/zip")
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.Name}))
	w.Header().Set("Content-Length", strconv.FormatInt(d.Size, 10))
	_, _ = io.Copy(w, io.NewSectionReader(d.file, 0, d.Size))
}

type stagingWriter struct {
	ctx  context.Context
	file *os.File
}

func (w stagingWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.file.Write(p)
}

func newDecryptToken() (string, error) {
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(token[:]), nil
}

func prepareDownload(ctx context.Context, service *synced.Service, src decryptSource) (*temporaryDownload, error) {
	var archive bool
	if src.upload == nil && src.item == nil {
		info, err := os.Stat(src.path)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, NewHTTPError(400, 400, "找不到备份目录或加密文件，请检查路径和读取权限。")
		}
		archive = info.IsDir()
	}
	token, err := newDecryptToken()
	if err != nil {
		return nil, err
	}
	file, err := newDownloadFile()
	if err != nil {
		return nil, NewHTTPError(500, 500, "无法创建临时文件，请检查服务器的临时目录和磁盘空间。")
	}
	d := &temporaryDownload{file: file, archive: archive}
	out := stagingWriter{ctx, file}
	if d.archive {
		d.Name = "fily-backup.zip"
		d.Files, err = service.RestoreZIP(src.path, out)
	} else {
		var meta *synced.Metadata
		switch {
		case src.upload != nil:
			meta, err = service.DecryptStream(src.upload, out)
		case src.item != nil:
			meta, err = service.RestoreItem(src.path, *src.item, out)
		default:
			meta, err = service.DecryptTo(src.path, out)
		}
		if err == nil {
			d.Name = filepath.Base(strings.ReplaceAll(meta.Path, "\\", "/"))
			if !filepath.IsLocal(d.Name) || d.Name == "." {
				err = errors.New("invalid output filename")
			}
			d.Files = 1
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		d.Size, err = file.Seek(0, io.SeekCurrent)
	}
	if err == nil {
		d.Token = token
		d.ExpiresIn = int(downloadLifetime.Seconds())
		d.expires = time.Now().Add(downloadLifetime)
		return d, nil
	}
	d.file.Close()
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, NewHTTPError(400, 400, "缺少备份索引或加密文件，请选择完整的 Fily v2 备份目录。")
	case errors.Is(err, os.ErrPermission):
		return nil, NewHTTPError(403, 403, "无法读写文件，请检查备份和临时目录的权限。")
	case errors.Is(err, syscall.ENOSPC):
		return nil, NewHTTPError(507, 507, "服务器临时目录的磁盘空间不足。")
	case errors.Is(err, synced.ErrInvalidZIPPath):
		return nil, NewHTTPError(400, 400, "备份中有无法打包为 ZIP 的路径，请使用命令行恢复。")
	default:
		return nil, NewHTTPError(400, 400, "解密校验失败，请确认密钥与备份匹配，且 Fily v2 备份完整无损。")
	}
}
