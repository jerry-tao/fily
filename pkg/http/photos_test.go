package http

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/photos"
	"github.com/stretchr/testify/assert"
)

func TestNewAPIReturnsAPIInstance(t *testing.T) {
	service := photos.NewService(nil)
	api := NewPhotosAPI(service)
	if api == nil {
		t.Error("expected API instance, got nil")
	}
	if api.router == nil {
		t.Error("expected router to be initialized, got nil")
	}
}

type mockPhotoImpl struct {
	photos         []*db.Photo
	total          int64
	albums         []*db.Album
	thumbnail      *photos.TmpImage
	cities         []db.TypeItem
	dates          []db.TypeItem
	m3u8           []byte
	ts             io.ReadCloser
	faces          []*db.Face
	recognitions   []*db.Recognition
	reRecognizeErr error
}

func (m *mockPhotoImpl) ListPhotoFolders() ([]db.PhotoFolder, error) {
	panic("unexpected ListPhotoFolders")
}
func (m *mockPhotoImpl) ListFolderPhotos(int, string, uint64, uint64) ([]*db.Photo, int64, error) {
	panic("unexpected ListFolderPhotos")
}

func (m *mockPhotoImpl) ListGroupPhotos(group, key string, offset, limit uint64) ([]*db.Photo, int64, error) {
	return m.ListPhotos(0, 0, "", nil, db.PhotoTypeAll, offset, limit)
}

func (m *mockPhotoImpl) Sources() []int            { return []int{} }
func (m *mockPhotoImpl) SetSource(int, bool) error { return nil }

func (m *mockPhotoImpl) CreateAlbum(album db.Album) error {
	return nil
}

func (m *mockPhotoImpl) ListAlbum() ([]*db.Album, error) {
	return m.albums, nil
}

func (m *mockPhotoImpl) UpdateAlbum(album db.Album) error {
	return nil
}

func (m *mockPhotoImpl) DeleteAlbum(id int) error {
	return nil
}

func (m *mockPhotoImpl) ListPhotos(bucketID, albumID int, city string, timeRange []int64, photoType db.PhotoType, offset, limit uint64) ([]*db.Photo, int64, error) {
	return m.photos, m.total, nil
}

func (m *mockPhotoImpl) ListCity() ([]db.TypeItem, error) {
	return m.cities, nil
}

func (m *mockPhotoImpl) ListDate() ([]db.TypeItem, error) {
	return m.dates, nil
}

func (m *mockPhotoImpl) Preview(id int, strategy string) (*photos.TmpImage, error) {
	return m.thumbnail, nil
}

func (m *mockPhotoImpl) M3U8(id int) ([]byte, error) {
	return m.m3u8, nil
}

func (m *mockPhotoImpl) LiveView(id int, live bool) (*photos.TmpImage, error) {
	return m.thumbnail, nil
}

func (m *mockPhotoImpl) ListUndetectedPhotos(offset, limit uint64) ([]*db.Photo, int64, error) {
	return m.photos, m.total, nil
}

func (m *mockPhotoImpl) CreateFace(face *db.Face) error {
	return nil
}

func (m *mockPhotoImpl) Recognize(recognition *db.Recognition) error {
	return nil
}

func (m *mockPhotoImpl) Detected(id int) error {
	return nil
}

func (m *mockPhotoImpl) DeleteFace(id int) error {
	return nil
}

func (m *mockPhotoImpl) ListFaces(n int) ([]*db.Face, error) {
	return m.faces, nil
}

func (m *mockPhotoImpl) UpdateFace(face *db.Face) error {
	return nil
}

func (m *mockPhotoImpl) DeleteRecognize(id int) error {
	return nil
}

func (m *mockPhotoImpl) ReRecognize(id int) error {
	return nil
}

func (m *mockPhotoImpl) ListRecognize(id int) ([]*db.Recognition, error) {
	return m.recognitions, nil
}

func (m *mockPhotoImpl) TS(id string, index int) (io.ReadCloser, error) {
	return m.ts, nil
}

func TestListPhotosReturnsPhotos(t *testing.T) {
	impl := &mockPhotoImpl{
		photos: []*db.Photo{
			{ID: 1},
			{ID: 2},
		},
		total: 2,
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/photos?bucket_id=1&album_id=1&offset=0&limit=10", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var res map[string]any
	json.NewDecoder(rr.Body).Decode(&res)
	if len(res["photos"].([]interface{})) != 2 {
		t.Errorf("expected 2 photos, got %d", len(res["photos"].([]*db.Photo)))
	}
	if res["total"].(float64) != 2 {
		t.Errorf("expected total 2, got %d", res["total"].(int64))
	}
}

func TestCreateAlbumCreatesAlbum(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	album := db.Album{Name: "album1"}
	body, _ := json.Marshal(album)
	req, _ := http.NewRequest("POST", "/albums", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestCreateAlbumHandlesInvalidJSON(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/albums", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestListAlbumsReturnsAlbums(t *testing.T) {
	impl := &mockPhotoImpl{
		albums: []*db.Album{
			{ID: 1, Name: "album1"},
			{ID: 2, Name: "album2"},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/albums", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var albums []*db.Album
	json.NewDecoder(rr.Body).Decode(&albums)
	if len(albums) != 2 {
		t.Errorf("expected 2 albums, got %d", len(albums))
	}
}

func TestUpdateAlbumUpdatesAlbum(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	album := db.Album{ID: 1, Name: "updated_album"}
	body, _ := json.Marshal(album)
	req, _ := http.NewRequest("PUT", "/albums/1", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestUpdateAlbumHandlesInvalidJSON(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("PUT", "/albums/1", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestDeleteAlbumDeletesAlbum(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("DELETE", "/albums/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestListCityReturnsCities(t *testing.T) {
	impl := &mockPhotoImpl{
		cities: []db.TypeItem{
			{Key: "City 1"},
			{Key: "City 2"},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/cities", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var cities []db.TypeItem
	json.NewDecoder(rr.Body).Decode(&cities)
	if len(cities) != 2 {
		t.Errorf("expected 2 cities, got %d", len(cities))
	}
}

func TestListDateReturnsDates(t *testing.T) {
	impl := &mockPhotoImpl{
		dates: []db.TypeItem{
			{
				Key: "Date 1",
			},
			{
				Key: "Date 2",
			},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/dates", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var dates []db.TypeItem
	json.NewDecoder(rr.Body).Decode(&dates)
	if len(dates) != 2 {
		t.Errorf("expected 2 dates, got %d", len(dates))
	}
}

type rsc struct {
	*bytes.Reader
}

func (r *rsc) Close() error {
	return nil
}

func TestThumbnailReturnsThumbnail(t *testing.T) {
	impl := &mockPhotoImpl{
		thumbnail: &photos.TmpImage{
			ReadSeekCloser: &rsc{bytes.NewReader([]byte("thumbnail"))},
			Name:           "thumbnail.jpg",
			ModTime:        time.Now(),
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/thumbnail?id=1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestThumbnailHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/thumbnail?id=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestLiveViewReturnsLiveView(t *testing.T) {
	impl := &mockPhotoImpl{
		thumbnail: &photos.TmpImage{
			Name:           "liveview.jpg",
			ModTime:        time.Now(),
			ReadSeekCloser: &rsc{bytes.NewReader([]byte("thumbnail"))},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/liveview?id=1&live=true", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestLiveViewHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/liveview?id=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestQuarterReturnsQuarterView(t *testing.T) {
	impl := &mockPhotoImpl{
		thumbnail: &photos.TmpImage{
			Name:           "quarter.jpg",
			ModTime:        time.Now(),
			ReadSeekCloser: &rsc{bytes.NewReader([]byte("thumbnail"))},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/quarter?id=1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestQuarterHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/quarter?id=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestPlayReturnsM3U8(t *testing.T) {
	impl := &mockPhotoImpl{
		m3u8: []byte("#EXTM3U\n#EXTINF:10,\nfileSequence0.ts\n"),
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/play?id=1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if rr.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Errorf("expected Content-Type application/vnd.apple.mpegurl, got %v", rr.Header().Get("Content-Type"))
	}
}

func TestPlayHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/play?id=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestTSReturnsTSFile(t *testing.T) {
	impl := &mockPhotoImpl{
		ts: io.NopCloser(bytes.NewReader([]byte("ts file content"))),
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/ts?id=1&index=0", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	if rr.Header().Get("Content-Type") != "video/MP2T" {
		t.Errorf("expected Content-Type video/MP2T, got %v", rr.Header().Get("Content-Type"))
	}
}

func TestTSHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/ts?id=0&index=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestTSHandlesInvalidIndex(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/ts?id=1&index=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestUndetectedReturnsUndetectedPhotos(t *testing.T) {
	impl := &mockPhotoImpl{
		photos: []*db.Photo{
			{ID: 1},
			{ID: 2},
		},
		total: 2,
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/undetected?offset=0&limit=10", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
	var res map[string]any
	json.NewDecoder(rr.Body).Decode(&res)
	if len(res["photos"].([]interface{})) != 2 {
		t.Errorf("expected 2 photos, got %d", len(res["photos"].([]*db.Photo)))
	}
	if res["total"].(float64) != 2 {
		t.Errorf("expected total 2, got %d", res["total"].(int64))
	}
}

func TestUndetectedHandlesInvalidOffsetAndLimit(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/undetected?offset=invalid&limit=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestCreateFaceCreatesFace(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	face := db.Face{Name: "face1"}
	body, _ := json.Marshal(face)
	req, _ := http.NewRequest("POST", "/faces", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestCreateFaceHandlesInvalidJSON(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/faces", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestDeleteFaceDeletesFace(t *testing.T) {
	impl := &mockPhotoImpl{
		faces: []*db.Face{
			{
				ID: 1,
			},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("DELETE", "/faces/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestDeleteFaceHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("DELETE", "/faces/invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestRecognizeHandlesRecognition(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	recognition := db.Recognition{ID: 1}
	body, _ := json.Marshal(recognition)
	req, _ := http.NewRequest("POST", "/recognize", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestRecognizeHandlesInvalidJSON(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/recognize", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestDetectedHandlesDetected(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/detected/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status OK, got %v", rr.Code)
	}
}

func TestDetectedHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/detected/invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status BadRequest, got %v", rr.Code)
	}
}

func TestListFacesReturnsFaces(t *testing.T) {
	impl := &mockPhotoImpl{
		faces: []*db.Face{
			{ID: 1, Name: "face1"},
			{ID: 2, Name: "face2"},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/faces?N=2", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	var faces []*db.Face
	json.NewDecoder(rr.Body).Decode(&faces)
	assert.Equal(t, 2, len(faces))
}

func TestUpdateFaceUpdatesFace(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	face := db.Face{ID: 1, Name: "updated_face"}
	body, _ := json.Marshal(face)
	req, _ := http.NewRequest("PUT", "/faces", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestUpdateFaceHandlesInvalidJSON(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("PUT", "/faces", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestDeleteRecognizeDeletesRecognize(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("DELETE", "/recognize/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestDeleteRecognizeHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("DELETE", "/recognize/invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestListRecognizeReturnsRecognitions(t *testing.T) {
	impl := &mockPhotoImpl{
		recognitions: []*db.Recognition{
			{ID: 1},
			{ID: 2},
		},
	}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/recognize?face_id=1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	var recognitions []*db.Recognition
	json.NewDecoder(rr.Body).Decode(&recognitions)
	assert.Equal(t, 2, len(recognitions))
}

func TestListRecognizeHandlesInvalidFaceID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("GET", "/recognize?face_id=invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}
func TestReRecognizeHandlesValidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/rerecognize/1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestReRecognizeHandlesInvalidID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/rerecognize/invalid", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestReRecognizeHandlesNegativeID(t *testing.T) {
	impl := &mockPhotoImpl{}
	api := NewPhotosAPI(impl)
	req, _ := http.NewRequest("POST", "/rerecognize/-1", nil)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}
