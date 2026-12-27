package http

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"github.com/jerry-tao/fily/pkg/fs"
)

func pathNotAllowedError() *Error {
	return NewHTTPError(http.StatusForbidden, http.StatusForbidden, "此路径不在允许访问的目录白名单内。")
}

// Only the decryption source picker also lists individual backup objects.
func encryptedFiles(root string, policy *fs.AccessPolicy) ([]fs.Dir, error) {
	if !filepath.IsAbs(root) || (policy != nil && policy.Restricted() && root == "/") { // "/" lists drives or allowed roots.
		return nil, nil
	}
	if policy != nil {
		var err error
		root, err = policy.CheckPath(root)
		if err != nil {
			return nil, pathNotAllowedError()
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var files []fs.Dir
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(entry.Name()), ".bin") {
			files = append(files, fs.Dir{Name: entry.Name(), Path: filepath.Join(root, entry.Name())})
		}
	}
	return files, nil
}

// The picker supplies an existing parent and one child name. Mkdir also
// rejects a name claimed by another request between browsing and creation.
func (s *APIService) createDirectory(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		ErrorResponse(NewHTTPError(415, 415, "请求须使用 JSON 格式。"), w)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
	if err != nil || json.Unmarshal(body, &input) != nil || !filepath.IsAbs(input.Parent) {
		ErrorResponse(NewHTTPError(400, 400, "请选择服务器上的父目录。"), w)
		return
	}
	name := strings.TrimSpace(input.Name)
	if !filepath.IsLocal(name) || name == "." || !validateFolderName(name) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || (os.PathSeparator == '\\' && strings.HasSuffix(name, ".")) {
		ErrorResponse(NewHTTPError(400, 400, "请输入有效的单个文件夹名称。"), w)
		return
	}

	if s.policy != nil {
		if _, err := s.policy.CheckPath(input.Parent); err != nil {
			ErrorResponse(pathNotAllowedError(), w)
			return
		}
	}

	parent, err := filepath.EvalSymlinks(input.Parent)
	if err == nil {
		path := filepath.Join(parent, name)
		if s.policy != nil {
			if _, err := s.policy.CheckPath(path); err != nil {
				ErrorResponse(pathNotAllowedError(), w)
				return
			}
		}
		err = os.Mkdir(path, 0o755)
		if err == nil {
			jsonResponse(http.StatusCreated, fs.Dir{Name: name, Path: path}, w)
			return
		}
	}
	switch {
	case errors.Is(err, os.ErrExist):
		err = NewHTTPError(409, 409, "当前目录已有同名文件或文件夹，请更换名称。")
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EROFS):
		err = NewHTTPError(403, 403, "当前目录不可写，请检查服务器权限或选择其他目录。")
	case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		err = NewHTTPError(404, 404, "父目录已不存在或不是文件夹，请返回重新选择。")
	case errors.Is(err, syscall.ENAMETOOLONG):
		err = NewHTTPError(400, 400, "文件夹名称或路径过长，请缩短名称。")
	}
	ErrorResponse(err, w)
}
