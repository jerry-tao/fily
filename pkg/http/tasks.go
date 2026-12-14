package http

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
)

type BackgroundTask struct {
	Name    string     `json:"name"`
	Running int        `json:"running"`
	Pending int        `json:"pending"`
	NextRun *time.Time `json:"nextRun"`
}

func (s *APIService) RegisterBackgroundTasks(database db.Database, snapshot func() []BackgroundTask) {
	s.router.HandleFunc("/system/tasks", func(w http.ResponseWriter, r *http.Request) {
		JSONResponse(snapshot(), w)
	}).Methods("GET")
	s.router.HandleFunc("/system/tasks/history", func(w http.ResponseWriter, r *http.Request) {
		runs, err := database.RecentTaskRuns()
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		JSONResponse(runs, w)
	}).Methods("GET")
}

func (s *APIService) RegisterBucketTasks(enqueue func(id int, scan bool) error) {
	s.router.HandleFunc("/buckets/{id}/{action:scan|sync}", func(w http.ResponseWriter, r *http.Request) {
		params := mux.Vars(r)
		id, err := strconv.Atoi(params["id"])
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		b, err := s.impl.GetBucket(id)
		if errors.Is(err, sql.ErrNoRows) {
			ErrorResponse(ErrNotFound, w)
			return
		}
		if err == nil {
			err = fs.CheckBucketMarker(b.Location, b.MarkerID)
		}
		if err == nil {
			err = enqueue(id, params["action"] == "scan")
		}
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}).Methods(http.MethodPost)
}

func (s *APIService) RegisterNotifications(database db.Database) {
	s.router.HandleFunc("/system/notifications", func(w http.ResponseWriter, r *http.Request) {
		list := database.RecentNotifications
		if r.URL.Query().Get("all") == "1" {
			list = database.AllNotifications
		}
		items, err := list()
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		JSONResponse(items, w)
	}).Methods("GET")
	s.router.HandleFunc("/system/notifications/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		details, err := database.NotificationDetails(id)
		if errors.Is(err, sql.ErrNoRows) {
			err = NewHTTPError(404, 404, "通知已过期或未保存明细")
		}
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		JSONResponse(details, w)
	}).Methods("GET")
}
