package http

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/eventbus"
	"github.com/jerry-tao/fily/pkg/fs"
)

func checkRegistrationMarker(b *db.Bucket, buckets []*db.Bucket, confirmation string) error {
	id, err := fs.ReadBucketMarker(b.Location)
	if errors.Is(err, fs.ErrMarkerMissing) {
		if confirmation != "" {
			return NewHTTPError(409, 409, "目录中的存储桶标记已移除，请重新核对目录。")
		}
		b.MarkerID = ""
		return nil
	}
	if err != nil {
		return NewHTTPError(409, 409, "无法读取存储桶标记："+err.Error())
	}
	for _, existing := range buckets {
		if existing.MarkerID == id {
			return NewHTTPError(409, 409, fmt.Sprintf(
				"此目录的标记属于本系统已配置的存储桶「%s」（%s），无法重复添加。如果目录已移动，请编辑该桶的服务器目录。",
				existing.Name, existing.Location))
		}
	}

	// Scope confirmation to both the directory the user reviewed and the marker read there.
	token := fmt.Sprintf("%x", sha256.Sum256([]byte(b.Location+"\x00"+id)))
	if confirmation != token {
		warning := NewHTTPError(409, 409, "此目录已有存储桶标记，本系统中没有对应的桶。标记可能来自已移除的桶或其他 Fily 系统。如果其他系统仍在使用此目录，同时修改文件可能导致其无法正常读取或同步。请核对后再添加。")
		warning.MarkerConfirmation = token
		return warning
	}
	b.MarkerID = id
	return nil
}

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
