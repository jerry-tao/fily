package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/eventbus"
	"github.com/jerry-tao/fily/pkg/fs"
)

func setMarkerStatus(b *db.Bucket) {
	err := fs.CheckBucketMarker(b.Location, b.MarkerID)
	switch {
	case err == nil:
		b.MarkerStatus = "ready"
	case errors.Is(err, fs.ErrMarkerMissing):
		b.MarkerStatus = "missing"
	case errors.Is(err, fs.ErrMarkerMismatch):
		b.MarkerStatus = "mismatch"
	default:
		b.MarkerStatus = "unavailable"
	}
}

// Only an explicit confirmation of the displayed directory can initialize
// a legacy bucket or replace a lost marker. Never create the directory itself.
func (s *APIService) bindBucketMarker(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	var input struct {
		Location string `json:"location"`
	}
	if err != nil || id <= 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	b, err := s.impl.GetBucket(id)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	if b.Location != input.Location || b.MarkerID == "" {
		ErrorResponse(NewHTTPError(409, 409, "存储桶配置已变更，请刷新后核对目录。"), w)
		return
	}
	if _, err := fs.BindBucketMarker(b.Location, b.MarkerID); err != nil {
		ErrorResponse(NewHTTPError(409, 409, "无法绑定当前目录："+err.Error()), w)
		return
	}
	b.MarkerStatus = "ready"
	eventbus.Emit("bucket.bound", b.ID)
	JSONResponse(b, w)
}
