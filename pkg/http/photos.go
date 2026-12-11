package http

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/photos"
)

type PhotoAPIImpl interface {
	ListPhotoFolders() ([]db.PhotoFolder, error)
	ListFolderPhotos(bucketID int, directory string, offset, limit uint64) ([]*db.Photo, int64, error)
	Sources() []int
	SetSource(id int, enabled bool) error
	ListGroupPhotos(group, key string, offset, limit uint64) ([]*db.Photo, int64, error)
	CreateAlbum(album db.Album) error
	ListAlbum() ([]*db.Album, error)
	UpdateAlbum(album db.Album) error
	DeleteAlbum(id int) error
	ListPhotos(bucketID, albumID int, city string, timeRange []int64, photoType db.PhotoType, offset, limit uint64) ([]*db.Photo, int64, error)
	ListCity() ([]db.TypeItem, error)
	ListDate() ([]db.TypeItem, error)
	Preview(id int, strategy string) (*photos.TmpImage, error)
	M3U8(id int) ([]byte, error)
	LiveView(id int, live bool) (*photos.TmpImage, error)
	ListUndetectedPhotos(offset, limit uint64) ([]*db.Photo, int64, error)
	CreateFace(face *db.Face) error
	Recognize(recognition *db.Recognition) error
	Detected(id int) error
	DeleteFace(id int) error
	ListFaces(n int) ([]*db.Face, error)
	UpdateFace(face *db.Face) error
	DeleteRecognize(id int) error
	ReRecognize(id int) error
	ListRecognize(id int) ([]*db.Recognition, error)
	TS(id string, index int) (io.ReadCloser, error)
}

type photoAPI struct {
	service PhotoAPIImpl
	router  *mux.Router
}

func NewPhotosAPI(service PhotoAPIImpl) *photoAPI {
	router := mux.NewRouter()
	api := &photoAPI{
		router:  router,
		service: service,
	}
	router.HandleFunc("/sources", api.listSources).Methods("GET")
	router.HandleFunc("/sources/{id:[0-9]+}", api.setSource).Methods("PUT", "DELETE")
	router.HandleFunc("/groups/{group:city|date}", api.groupPhotos).Methods("GET")
	router.HandleFunc("/photos", api.listPhotos).Methods("GET")
	router.HandleFunc("/folders", api.listFolders).Methods("GET")
	router.HandleFunc("/folders/{id:[0-9]+}", api.folderPhotos).Methods("GET")
	router.HandleFunc("/albums", api.listAlbums).Methods("GET")
	router.HandleFunc("/albums", api.createAlbum).Methods("POST")
	router.HandleFunc("/albums/{id}", api.updateAlbum).Methods("PUT")
	router.HandleFunc("/albums/{id}", api.deleteAlbum).Methods("DELETE")
	router.HandleFunc("/cities", api.listCity).Methods("GET")
	router.HandleFunc("/dates", api.listDate).Methods("GET")
	router.HandleFunc("/thumbnail", api.thumbnail).Methods("GET")
	router.HandleFunc("/liveview", api.liveView).Methods("GET")
	router.HandleFunc("/play", api.play).Methods("GET")
	router.HandleFunc("/ts", api.ts).Methods("GET")
	router.HandleFunc("/undetected", api.undetected).Methods("GET")
	router.HandleFunc("/faces", api.createFace).Methods("POST")
	router.HandleFunc("/faces/{id}", api.deleteFace).Methods("DELETE")
	router.HandleFunc("/recognize", api.recognize).Methods("POST")
	router.HandleFunc("/quarter", api.quarter).Methods("GET")
	router.HandleFunc("/detected/{id}", api.detected).Methods("POST")
	router.HandleFunc("/faces", api.listFaces).Methods("GET")
	router.HandleFunc("/faces", api.updateFace).Methods("PUT")
	router.HandleFunc("/recognize", api.listRecognize).Methods("GET")
	router.HandleFunc("/rerecognize/{photo_id}", api.reRecognize).Methods("POST")
	router.HandleFunc("/recognize/{id}", api.deleteRecognize).Methods("DELETE")

	return api
}

func (a *photoAPI) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	a.router.ServeHTTP(writer, request)
}

func (a *photoAPI) listSources(w http.ResponseWriter, _ *http.Request) {
	JSONResponse(a.service.Sources(), w)
}

func (a *photoAPI) listFolders(w http.ResponseWriter, _ *http.Request) {
	folders, err := a.service.ListPhotoFolders()
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	JSONResponse(folders, w)
}

func (a *photoAPI) folderPhotos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	directory := q.Get("path")
	if err != nil || id < 1 || !path.IsAbs(directory) || path.Clean(directory) != directory {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	offset, _ := strconv.ParseUint(q.Get("offset"), 10, 64)
	limit, _ := strconv.ParseUint(q.Get("limit"), 10, 64)
	items, total, err := a.service.ListFolderPhotos(id, directory, offset, limit)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	JSONResponse(map[string]any{"photos": items, "total": total}, w)
}

func (a *photoAPI) setSource(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id < 1 {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	if err := a.service.SetSource(id, r.Method == http.MethodPut); err != nil {
		photoMediaError(err, w)
		return
	}
	JSONResponse(a.service.Sources(), w)
}

func (a *photoAPI) groupPhotos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !q.Has("key") {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	offset, _ := strconv.ParseUint(q.Get("offset"), 10, 64)
	limit, _ := strconv.ParseUint(q.Get("limit"), 10, 64)
	items, total, err := a.service.ListGroupPhotos(mux.Vars(r)["group"], q.Get("key"), offset, limit)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	JSONResponse(map[string]any{"photos": items, "total": total}, w)
}

func (a *photoAPI) listPhotos(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	city := params.Get("city")
	startStr := params["start"]
	endStr := params["end"]
	offsetStr := params.Get("offset")
	limitStr := params.Get("limit")
	bucketIDStr := params.Get("bucket_id")
	albumIDStr := params.Get("album_id")
	photoTypeStr := params.Get("video")

	var photoType db.PhotoType

	switch photoTypeStr {
	case "photo":
		photoType = db.PhotoTypePhoto
	case "video":
		photoType = db.PhotoTypeVideo
	default:
		photoType = db.PhotoTypeAll
	}

	var timeRange []int64

	if len(startStr) > 0 && len(endStr) > 0 {
		start, _ := strconv.ParseInt(startStr[0], 10, 64)
		end, _ := strconv.ParseInt(endStr[0], 10, 64)
		timeRange = []int64{start, end}
	}

	offset, _ := strconv.ParseUint(offsetStr, 10, 64)
	limit, _ := strconv.ParseUint(limitStr, 10, 64)
	bucketID, _ := strconv.Atoi(bucketIDStr)
	albumID, _ := strconv.Atoi(albumIDStr)

	photos, total, err := a.service.ListPhotos(bucketID, albumID, city, timeRange, photoType, offset, limit)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	res := map[string]any{
		"photos": photos,
		"total":  total,
	}
	JSONResponse(res, writer)
}

func (a *photoAPI) createAlbum(writer http.ResponseWriter, request *http.Request) {
	var album db.Album
	err := json.NewDecoder(request.Body).Decode(&album)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	err = a.service.CreateAlbum(album)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}

	writer.WriteHeader(http.StatusOK)
}

func (a *photoAPI) listAlbums(writer http.ResponseWriter, request *http.Request) {
	albums, err := a.service.ListAlbum()
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	err = json.NewEncoder(writer).Encode(albums)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

func (a *photoAPI) updateAlbum(writer http.ResponseWriter, request *http.Request) {
	var album db.Album
	err := json.NewDecoder(request.Body).Decode(&album)
	if err != nil {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, err.Error()), writer)
		return
	}
	err = a.service.UpdateAlbum(album)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	writer.WriteHeader(http.StatusOK)
}

func (a *photoAPI) deleteAlbum(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	id, _ := strconv.Atoi(params["id"])
	err := a.service.DeleteAlbum(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	writer.WriteHeader(http.StatusOK)
}

func (a *photoAPI) listCity(writer http.ResponseWriter, request *http.Request) {
	cities, err := a.service.ListCity()
	if err != nil {
		log.Error("request city error:", err)
		ErrorResponse(err, writer)

		return
	}
	JSONResponse(cities, writer)
}

func (a *photoAPI) listDate(writer http.ResponseWriter, request *http.Request) {
	dates, err := a.service.ListDate()
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
	JSONResponse(dates, writer)
}

func photoMediaError(err error, writer http.ResponseWriter) {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
		err = ErrNotFound
	}
	ErrorResponse(err, writer)
}

func (a *photoAPI) thumbnail(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	idStr := params.Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}
	thumbnail, err := a.service.Preview(id, "thumbnail")
	if err != nil {
		photoMediaError(err, writer)
		return
	}

	defer thumbnail.Close()
	writer.Header().Set("Cache-Control", "no-store")
	http.ServeContent(writer, request, thumbnail.Name, thumbnail.ModTime, thumbnail)
}

func (a *photoAPI) liveView(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	idStr := params.Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}

	live := params.Get("live")
	// if live is true, return the live view mov
	image, err := a.service.LiveView(id, live != "")
	if err != nil {
		photoMediaError(err, writer)
		return
	}

	defer image.Close()
	writer.Header().Set("Cache-Control", "no-store")
	http.ServeContent(writer, request, image.Name, image.ModTime, image)
}

func (a *photoAPI) quarter(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	idStr := params.Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}

	image, err := a.service.LiveView(id, false)
	if err != nil {
		photoMediaError(err, writer)
		return
	}

	defer image.Close()
	writer.Header().Set("Cache-Control", "no-store")
	http.ServeContent(writer, request, image.Name, image.ModTime, image)
}

// play return the m3u8 file for the video
func (a *photoAPI) play(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	idStr := params.Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}

	// if live is true, return the live view mov
	m3u8, err := a.service.M3U8(id)
	if err != nil {
		photoMediaError(err, writer)
		return
	}

	writer.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	writer.Header().Set("Content-Disposition", "attachment; filename=play.m3u8")
	_, err = writer.Write(m3u8)
	if err != nil {
		// we don't ErrorResponse here because we have already in write error
		log.Error("write m3u8 error:", err)
	}
}

func (a *photoAPI) ts(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	idStr := params.Get("id")
	if idStr == "" {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}
	indexStr := params.Get("index")
	index, err := strconv.Atoi(indexStr)
	if err != nil || index < 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}

	// if live is true, return the live view mov
	ts, err := a.service.TS(idStr, index)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	writer.Header().Set("Content-Type", "video/MP2T")
	writer.Header().Set("Content-Disposition", "attachment; filename=play.ts")
	_, _ = io.Copy(writer, ts)
}

func (a *photoAPI) undetected(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	offsetStr := params.Get("offset")
	limitStr := params.Get("limit")
	// TODO in fact we allow it both be zero
	offset, err := strconv.ParseUint(offsetStr, 10, 64)
	if err != nil {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid offset"), writer)
		return
	}
	limit, err := strconv.ParseUint(limitStr, 10, 64)
	if err != nil {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid limit"), writer)
		return
	}
	photos, total, err := a.service.ListUndetectedPhotos(offset, limit)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
	res := map[string]any{
		"photos": photos,
		"total":  total,
	}
	err = json.NewEncoder(writer).Encode(res)
	if err != nil {
		ErrorResponse(err, writer)
	}
}

func (a *photoAPI) createFace(writer http.ResponseWriter, request *http.Request) {
	var face db.Face
	err := json.NewDecoder(request.Body).Decode(&face)
	if err != nil {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid json"), writer)
		return
	}
	err = a.service.CreateFace(&face)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
	err = json.NewEncoder(writer).Encode(&face)
	if err != nil {
		ErrorResponse(err, writer)
	}
}

func (a *photoAPI) deleteFace(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}
	err = a.service.DeleteFace(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
}

func (a *photoAPI) recognize(writer http.ResponseWriter, request *http.Request) {
	var recognition db.Recognition
	err := json.NewDecoder(request.Body).Decode(&recognition)
	if err != nil {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid json"), writer)
		return
	}
	err = a.service.Recognize(&recognition)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
}

func (a *photoAPI) detected(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}
	err = a.service.Detected(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
}

// n
func (a *photoAPI) listFaces(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	nStr := params.Get("N")
	n, _ := strconv.Atoi(nStr) // TODO should be a default value
	faces, err := a.service.ListFaces(n)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
	err = json.NewEncoder(writer).Encode(faces)
	if err != nil {
		ErrorResponse(err, writer)
	}
}

func (a *photoAPI) updateFace(writer http.ResponseWriter, request *http.Request) {
	var face db.Face
	err := json.NewDecoder(request.Body).Decode(&face)
	if err != nil {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, http.StatusBadRequest, "invalid json"), writer)
		return
	}
	err = a.service.UpdateFace(&face)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}

	writer.WriteHeader(http.StatusOK)
}

func (a *photoAPI) deleteRecognize(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}
	err = a.service.DeleteRecognize(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
}

func (a *photoAPI) listRecognize(writer http.ResponseWriter, request *http.Request) {
	params := request.URL.Query()
	faceIDStr := params.Get("face_id")
	faceID, err := strconv.Atoi(faceIDStr)
	if err != nil || faceID <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}

	recognitions, err := a.service.ListRecognize(faceID)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
	err = json.NewEncoder(writer).Encode(recognitions)
	// TODO this may be a bug, maybe write error and can't response error anymore.
	if err != nil {
		ErrorResponse(err, writer)
	}
}

func (a *photoAPI) reRecognize(writer http.ResponseWriter, request *http.Request) {
	params := mux.Vars(request)
	idStr := params["photo_id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		ErrorResponse(NewHTTPError(http.StatusBadRequest, 0, "id is required"), writer)
		return
	}
	err = a.service.ReRecognize(id)
	if err != nil {
		ErrorResponse(err, writer)
		return
	}
}
