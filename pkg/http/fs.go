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

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

func NewFileService(fs fs.FileSystem) *FileService {
	return &FileService{fs: fs}
}

type FileService struct {
	fs fs.FileSystem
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
	s = NewFileService(fs.WithActor(s.fs, fileActor(request, "web")))
	// If it's dir, we used query param to create dir.
	q := request.URL.Query()
	isCopy := q.Has("copy")
	isMove := q.Has("move")
	isDir := q.Has("dir")
	fileName := q.Get("file")
	source := q.Get("source")
	// TODO it's should not be a handle(w,r) func
	if isCopy {
		if err := s.handleCopy(source, fileName); err != nil {
			ErrorResponse(err, writer)
		}

		writer.WriteHeader(http.StatusOK)

		return
	}
	if isMove {
		if err := s.handleMove(source, fileName); err != nil {
			ErrorResponse(err, writer)
		}

		writer.WriteHeader(http.StatusOK)

		return
	}
	if isDir {
		if err := s.handleDir(fileName); err != nil {
			ErrorResponse(err, writer)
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

func (s *FileService) handleMove(source, target string) error {
	return s.fs.Move(source, target)
}

func (s *FileService) handleDir(dir string) error {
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

	checksumStr := request.Header.Get("Content-Checksum")
	if checksumStr != "" {
		checksum, err := hex.DecodeString(checksumStr)
		if err != nil {
			log.Error(err.Error())
		}

		targetFile.SetChecksum(checksum)
	}

	size, err := targetFile.ReadFrom(part)
	if err != nil {
		_ = targetFile.Close()
		log.Error(err)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			http.Error(writer, "Incomplete upload", http.StatusBadRequest)
			return
		}
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	targetFile.SetSize(size)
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
