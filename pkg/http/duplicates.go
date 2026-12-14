package http

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
)

func (s *APIService) RegisterDuplicates(database db.Database, scan func() error) {
	cleaner := &fs.DuplicateCleaner{DB: database}
	s.router.HandleFunc("/system/duplicates/scan", func(w http.ResponseWriter, _ *http.Request) {
		if err := scan(); err != nil {
			ErrorResponse(err, w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods("POST")

	s.router.HandleFunc("/system/duplicates/similar-images/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		groups, err := database.Duplicates().SimilarImages(id)
		if errors.Is(err, sql.ErrNoRows) {
			err = NewHTTPError(404, 404, "检测通知已过期或没有相似图片")
		}
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		JSONResponse(groups, w)
	}).Methods("GET")

	s.router.HandleFunc("/system/duplicates/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		var report db.DuplicateReport
		if r.Method == http.MethodPost {
			account, _ := r.Context().Value(accountContextKey{}).(int)
			report, err = cleaner.CleanAs(id, account)
		} else {
			report, err = database.Duplicates().Report(id)
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = NewHTTPError(404, 404, "检测通知已过期或没有可清理的副本")
		}
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		JSONResponse(report, w)
	}).Methods("GET", "POST")
}
