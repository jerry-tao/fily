package http

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/people"
)

func peopleResponse(w http.ResponseWriter, value any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, sql.ErrNoRows) {
			code = http.StatusNotFound
		}
		if errors.Is(err, db.ErrInvalidValue) {
			code = http.StatusBadRequest
		}
		ErrorResponse(NewHTTPError(code, 0, err.Error()), w)
		return
	}
	JSONResponse(value, w)
}
func NewPeopleAPI(s *people.Service) http.Handler {
	router := mux.NewRouter()
	router.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) { v, err := s.Status(); peopleResponse(w, v, err) }).Methods("GET")
	router.HandleFunc("/suggestions", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Store.MergeSuggestions(s.Sources())
		peopleResponse(w, v, err)
	}).Methods("GET")
	router.HandleFunc("/settings", func(w http.ResponseWriter, r *http.Request) {
		var cfg people.Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		if err := s.Configure(cfg); err != nil {
			ErrorResponse(NewHTTPError(400, 0, err.Error()), w)
			return
		}
		peopleResponse(w, true, nil)
	}).Methods("PUT")
	router.HandleFunc("/list", func(w http.ResponseWriter, r *http.Request) {
		cfg, err := people.Configured()
		if err != nil {
			peopleResponse(w, nil, err)
			return
		}
		v, err := s.Store.List(s.Sources(), cfg.Threshold)
		peopleResponse(w, v, err)
	}).Methods("GET")
	router.HandleFunc("/photos/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(mux.Vars(r)["id"])
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		var offset uint64
		if raw := r.URL.Query().Get("offset"); raw != "" {
			offset, err = strconv.ParseUint(raw, 10, 63)
			if err != nil {
				ErrorResponse(ErrInvalidParam, w)
				return
			}
		}
		items, total, err := s.Store.Photos(s.Sources(), id, offset, 48)
		peopleResponse(w, map[string]any{"photos": items, "total": total}, err)
	}).Methods("GET")
	router.HandleFunc("/photo-faces/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(mux.Vars(r)["id"])
		if err != nil || id <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		faces, err := s.Store.PhotoFaces(s.Sources(), id)
		peopleResponse(w, faces, err)
	}).Methods("GET")
	router.HandleFunc("/members/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(mux.Vars(r)["id"])
		off := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			var err error
			off, err = strconv.Atoi(raw)
			if err != nil || off < 0 {
				ErrorResponse(ErrInvalidParam, w)
				return
			}
		}
		v, err := s.Store.Members(s.Sources(), id, off)
		peopleResponse(w, v, err)
	}).Methods("GET")
	router.HandleFunc("/avatar/{id:[0-9]+}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(mux.Vars(r)["id"])
		v, err := s.Store.Avatar(s.Sources(), id)
		if err != nil || len(v) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(v)
	}).Methods("GET")
	router.HandleFunc("/actions", func(w http.ResponseWriter, r *http.Request) {
		var a db.PersonAction
		if err := json.NewDecoder(r.Body).Decode(&a); err != nil || a.ID <= 0 {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		var err error
		if a.Action == "rescan" {
			err = s.Store.Rescan(s.Sources(), a.ID)
			s.Wake()
		} else {
			err = s.Store.Edit(s.Sources(), a)
		}
		peopleResponse(w, true, err)
	}).Methods("POST")
	router.HandleFunc("/models", func(w http.ResponseWriter, r *http.Request) {
		err := s.InstallModels(r.Context())
		peopleResponse(w, true, err)
	}).Methods("POST")
	router.HandleFunc("/retry", func(w http.ResponseWriter, r *http.Request) {
		err := s.Store.Retry(s.Sources())
		s.Wake()
		peopleResponse(w, true, err)
	}).Methods("POST")
	return router
}
