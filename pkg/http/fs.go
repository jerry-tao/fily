package http

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/video"
	"github.com/zeebo/xxh3"
)

func NewFileService(fs fs.FileSystem) *FileService {
	return NewFileServiceWithTickets(fs, NewMediaTicketStore())
}

func NewFileServiceWithTickets(fs fs.FileSystem, tickets *MediaTicketStore) *FileService {
	if tickets == nil {
		tickets = NewMediaTicketStore()
	}
	return &FileService{fs: fs, transfers: NewFileTransferManager(), tickets: tickets}
}

type FileService struct {
	fs        fs.FileSystem
	transfers *FileTransferManager
	tickets   *MediaTicketStore
	vsOnce    sync.Once
	vs        *video.Service
	remuxOnce sync.Once
	remux     *video.RemuxManager
}

func (s *FileService) Transfers() *FileTransferManager {
	return s.transfers
}

func fileActor(r *http.Request, source string) audit.Actor {
	if p, ok := principalFromRequest(r); ok {
		if p.Method == authMethodAPIKey {
			return audit.Actor{Source: "api", AccountID: p.AccountID, TokenID: p.TokenID}
		}
		return audit.Actor{Source: source, AccountID: p.AccountID}
	}
	account, _ := r.Context().Value(accountContextKey{}).(int)
	return audit.Actor{Source: source, AccountID: account}
}

func (s *FileService) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet, http.MethodHead:
		s.GetFile(writer, request)
	case http.MethodPost, http.MethodPut:
		s.PostFile(writer, request)
	case http.MethodDelete:
		s.DeleteFile(writer, request)
	}
}

// GetFile is a http handler to get file from file system
// Currently, it only support get file, not support get dir.
func (s *FileService) GetFile(writer http.ResponseWriter, request *http.Request) {
	// So we assume the file is /{bucketName}/{filePath} or /{bucketId}/{fileId}
	// if we use id based, just use the id will be enough.
	// To be honest, id based is easier to implement. but name based is more user friendly.
	// don't make it too complex, just use ID based.
	path := request.URL.Path
	if path == "" || path == "/" {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	fileStat, err := s.fs.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrBucketOffline) {
			writer.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writer.WriteHeader(http.StatusNotFound)
		return
	}
	if fileStat.IsDir() {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	switch request.URL.Query().Get("preview") {
	case "1":
		s.servePreview(writer, request, fileStat)
		return
	case "tracks":
		s.servePreviewTracks(writer, request, fileStat)
		return
	case "streams":
		s.servePreviewStreams(writer, request, fileStat)
		return
	case "hls":
		s.servePreviewHLS(writer, request, fileStat)
		return
	case "ts":
		s.servePreviewTS(writer, request, fileStat)
		return
	}
	file, err := s.fs.Open(path)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer file.Close()
	// Set the Content-Disposition header to suggest a filename
	writer.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileStat.Name()}))
	http.ServeContent(writer, request, fileStat.Name(), fileStat.ModTime(), file)
}

func (s *FileService) PostFile(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Query().Get("preview") == "play-ticket" {
		s.servePreviewPlayTicket(writer, request)
		return
	}
	s = &FileService{fs: fs.WithActor(s.fs, fileActor(request, "web")), transfers: s.transfers, tickets: s.tickets}
	// If it's dir, we used query param to create dir.
	q := request.URL.Query()
	isCopy := q.Has("copy")
	isMove := q.Has("move")
	isRename := q.Has("rename")
	isDir := q.Has("dir")
	fileName := q.Get("file")
	source := q.Get("source")
	// TODO it's should not be a handle(w,r) func
	if isCopy {
		if err := s.handleCopy(source, fileName); err != nil {
			ErrorResponse(err, writer)
			return
		}

		writer.WriteHeader(http.StatusOK)

		return
	}
	if isRename {
		if err := s.transfers.CheckActiveSource(source); err != nil {
			writeFileMutationError("rename", err, writer)
			return
		}
		if err := s.handleRename(source, fileName); err != nil {
			writeFileMutationError("rename", err, writer)
			return
		}

		writer.WriteHeader(http.StatusOK)

		return
	}
	if isMove {
		if err := s.transfers.CheckActiveSource(source); err != nil {
			writeFileMutationError("move", err, writer)
			return
		}
		if q.Get("async") == "1" {
			if mover, ok := s.fs.(fs.AsyncMover); ok {
				pending, err := mover.StartMove(source, fileName)
				if err != nil {
					writeFileMutationError("move", err, writer)
					return
				}
				if pending == nil {
					writer.WriteHeader(http.StatusOK)
					return
				}
				task, err := s.transfers.Start(pending)
				if err != nil {
					writeFileMutationError("move", err, writer)
					return
				}
				jsonResponse(http.StatusAccepted, map[string]any{"task": task}, writer)
				return
			}
		}
		if err := s.handleMove(source, fileName); err != nil {
			writeFileMutationError("move", err, writer)
			return
		}

		writer.WriteHeader(http.StatusOK)

		return
	}
	if isDir {
		if err := s.handleDir(fileName); err != nil {
			writeFileMutationError("mkdir", err, writer)
			return
		}

		writer.WriteHeader(http.StatusOK)

		return
	}

	s.handleUpload(request, writer)
}

func (s *FileService) DeleteFile(writer http.ResponseWriter, request *http.Request) {
	file := request.URL.Path
	if file == "" || file == "/" {
		jsonResponse(http.StatusBadRequest, Error{Code: http.StatusBadRequest, Err: "文件路径无效"}, writer)
		return
	}
	if err := s.transfers.CheckActiveSource(file); err != nil {
		writeFileMutationError("move", err, writer)
		return
	}
	err := fs.WithActor(s.fs, fileActor(request, "web")).RemoveAll(file)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
			jsonResponse(http.StatusNotFound, Error{Code: http.StatusNotFound, Err: "文件已不存在"}, writer)
		case errors.Is(err, fs.ErrBucketOffline):
			jsonResponse(http.StatusConflict, Error{Code: http.StatusConflict, Err: err.Error()}, writer)
		case errors.Is(err, os.ErrInvalid), errors.Is(err, fs.ErrInvalidPath):
			jsonResponse(http.StatusBadRequest, Error{Code: http.StatusBadRequest, Err: "文件路径无效"}, writer)
		case errors.Is(err, os.ErrPermission):
			jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: "没有删除此文件的权限"}, writer)
		default:
			log.Error("delete file: ", err)
			jsonResponse(http.StatusInternalServerError, Error{Code: http.StatusInternalServerError, Err: "删除文件失败"}, writer)
		}
		return
	}

	writer.WriteHeader(http.StatusOK)
}

func (s *FileService) handleCopy(source, target string) error {
	return s.fs.Copy(source, target)
}

func (s *FileService) handleRename(source, target string) error {
	srcBucket, srcRel, ok := splitVirtualEntryPath(source)
	if !ok {
		return NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "文件路径无效")
	}
	dstBucket, dstRel, ok := splitVirtualEntryPath(target)
	if !ok {
		return NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "请输入有效的文件或文件夹名称")
	}
	if srcBucket != dstBucket || path.Dir(srcRel) != path.Dir(dstRel) {
		return NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "重命名只能在同一目录内进行")
	}
	newName := path.Base(dstRel)
	if !validEntryName(newName) {
		return NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "请输入有效的文件或文件夹名称")
	}
	if srcRel == dstRel {
		return fs.ErrSamePath
	}
	if renamer, ok := s.fs.(fs.StrictRenamer); ok {
		return renamer.RenameExact(source, target)
	}
	return s.fs.Rename(source, target)
}

func (s *FileService) handleMove(source, target string) error {
	return s.fs.Move(source, target)
}

func splitVirtualEntryPath(raw string) (bucket, rel string, ok bool) {
	if raw == "" || strings.ContainsRune(raw, 0) || strings.ContainsRune(raw, '\\') {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(raw, "/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 {
		return "", "", false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", "", false
		}
	}
	return parts[0], "/" + strings.Join(parts[1:], "/"), true
}

func validEntryName(name string) bool {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." {
		return false
	}
	if !filepath.IsLocal(name) || !validateFolderName(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	if os.PathSeparator == '\\' && strings.HasSuffix(name, ".") {
		return false
	}
	return true
}

func fileMutationError(action string, err error) (int, string) {
	var he *Error
	if errors.As(err, &he) {
		return he.httpCode, he.Err
	}
	switch {
	case errors.Is(err, fs.ErrMoveIntoSelf):
		return http.StatusBadRequest, "不能将文件夹移动到自身或其子目录中"
	case errors.Is(err, fs.ErrSamePath):
		if action == "rename" {
			return http.StatusBadRequest, "新名称与原名称相同"
		}
		return http.StatusBadRequest, "目标目录与当前位置相同"
	case errors.Is(err, fs.ErrTargetNotExist):
		return http.StatusNotFound, "目标目录已不存在"
	case errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		if action == "mkdir" {
			return http.StatusNotFound, "父目录已不存在"
		}
		return http.StatusNotFound, "源文件或文件夹已不存在"
	case errors.Is(err, os.ErrExist):
		if action == "rename" || action == "mkdir" {
			return http.StatusConflict, "当前目录已存在同名文件或文件夹"
		}
		return http.StatusConflict, "目标目录中已存在同名文件或文件夹"
	case errors.Is(err, fs.ErrBucketOffline):
		return http.StatusConflict, err.Error()
	case errors.Is(err, syscall.ENOTDIR):
		return http.StatusBadRequest, "目标路径不是文件夹"
	case errors.Is(err, syscall.ENAMETOOLONG):
		return http.StatusBadRequest, "名称或路径过长，请缩短名称"
	case errors.Is(err, os.ErrInvalid), errors.Is(err, fs.ErrInvalidPath):
		return http.StatusBadRequest, "文件路径无效"
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EROFS):
		switch action {
		case "rename":
			return http.StatusForbidden, "没有重命名此项目的权限"
		case "mkdir":
			return http.StatusForbidden, "没有创建文件夹的权限"
		default:
			return http.StatusForbidden, "没有移动此项目的权限"
		}
	default:
		log.Errorf("%s file: %v", action, err)
		switch action {
		case "rename":
			return http.StatusInternalServerError, "重命名失败"
		case "mkdir":
			return http.StatusInternalServerError, "创建文件夹失败"
		default:
			return http.StatusInternalServerError, "移动失败"
		}
	}
}

func writeFileMutationError(action string, err error, writer http.ResponseWriter) {
	var he *Error
	if errors.As(err, &he) {
		jsonResponse(he.httpCode, he, writer)
		return
	}
	code, msg := fileMutationError(action, err)
	jsonResponse(code, Error{Code: code, Err: msg}, writer)
}

func (s *FileService) handleDir(dir string) error {
	if maker, ok := s.fs.(fs.StrictMkdir); ok {
		_, rel, ok := splitVirtualEntryPath(dir)
		if !ok || !validEntryName(path.Base(rel)) {
			return NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "请输入有效的文件夹名称")
		}
		return maker.MkdirExact(dir, 0o755)
	}
	return s.fs.MkdirAll(dir, os.ModePerm)
}

func (s *FileService) handleUpload(request *http.Request, writer http.ResponseWriter) {
	fileName := request.URL.Query().Get("file")
	part, err := uploadFilePart(request)

	if err != nil {
		audit.File(fileActor(request, "web"), "upload", fileName).Record(errors.New("invalid multipart file"))
		http.Error(writer, "Unable to retrieve file", http.StatusBadRequest)
		return
	}
	defer part.Close()
	if request.URL.Query().Get("mkdirp") == "1" {
		if bucket, rel, ok := splitVirtualEntryPath(fileName); ok {
			parentRel := path.Dir(rel)
			if parentRel != "/" && parentRel != "." && parentRel != "" {
				if err := s.fs.MkdirAll("/"+bucket+parentRel, 0o755); err != nil {
					log.Error("mkdirp upload parent:", err)
					writer.WriteHeader(http.StatusInternalServerError)
					return
				}
			}
		}
	}
	var targetFile fs.File
	if request.URL.Query().Get("overwrite") == "1" {
		targetFile, err = s.fs.Create(fileName)
	} else {
		targetFile, err = s.fs.OpenFile(fileName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0666)
	}
	if errors.Is(err, os.ErrExist) {
		writer.WriteHeader(http.StatusConflict)
		return
	}
	if err != nil {
		log.Error(err.Error())
		writer.WriteHeader(http.StatusInternalServerError)

		return
	}

	committed := false
	defer func() {
		if !committed {
			_ = fs.DiscardFile(targetFile)
		}
	}()

	var expectedChecksum []byte
	checksumStr := strings.TrimSpace(request.Header.Get("Content-Checksum"))
	if checksumStr != "" {
		decoded, err := hex.DecodeString(checksumStr)
		if err != nil || len(decoded) != 8 {
			http.Error(writer, "Invalid Content-Checksum", http.StatusBadRequest)
			return
		}
		expectedChecksum = decoded
	}

	hasher := xxh3.New()
	size, err := targetFile.ReadFrom(io.TeeReader(part, hasher))
	if err != nil {
		log.Error(err)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			http.Error(writer, "Incomplete upload", http.StatusBadRequest)
			return
		}
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	actualChecksum := hasher.Sum(nil)
	if len(expectedChecksum) > 0 && !strings.EqualFold(hex.EncodeToString(expectedChecksum), hex.EncodeToString(actualChecksum)) {
		http.Error(writer, "Checksum mismatch", http.StatusBadRequest)
		return
	}
	targetFile.SetChecksum(actualChecksum)
	targetFile.SetSize(size)
	committed = true
	if err = targetFile.Close(); errors.Is(err, os.ErrExist) {
		writer.WriteHeader(http.StatusConflict)
		return
	} else if err != nil {
		log.Error(err)
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	writer.WriteHeader(http.StatusOK)
}

func uploadFilePart(request *http.Request) (*multipart.Part, error) {
	reader, err := request.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := reader.NextPart()
		if err != nil {
			return nil, err
		}
		if part.FormName() == "file" && part.FileName() != "" {
			return part, nil
		}
		_ = part.Close()
	}
}
