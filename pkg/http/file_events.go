package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/pkg/db"
)

func parseCSVValues(values []string, allowed []string) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	var out []string
	for _, raw := range values {
		if raw == "" {
			return nil, ErrInvalidParam
		}
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" || !slices.Contains(allowed, part) {
				return nil, ErrInvalidParam
			}
			if !slices.Contains(out, part) {
				out = append(out, part)
			}
		}
	}
	return out, nil
}

func parseFileEventQuery(q url.Values) (db.FileEventQuery, error) {
	query := db.FileEventQuery{
		Directory: q.Get("dir"),
		Limit:     db.DefaultFileEventLimit,
	}
	if q.Has("after") {
		raw := q.Get("after")
		if raw == "latest" {
			query.Latest = true
		} else {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				return query, ErrInvalidParam
			}
			query.After = n
		}
	}
	if q.Has("bucketId") {
		n, err := strconv.Atoi(q.Get("bucketId"))
		if err != nil || n <= 0 {
			return query, ErrInvalidParam
		}
		query.BucketID = n
	}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > db.MaxFileEventLimit {
			return query, ErrInvalidParam
		}
		query.Limit = n
	}
	var err error
	if q.Has("type") {
		query.Types, err = parseCSVValues(q["type"], db.ValidFileEventTypes())
		if err != nil {
			return query, err
		}
	}
	if q.Has("source") {
		query.Sources, err = parseCSVValues(q["source"], db.ValidFileEventSources())
		if err != nil {
			return query, err
		}
	}
	return query, nil
}

func (s *APIService) listFileEvents(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	query, err := parseFileEventQuery(q)
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	page, err := s.impl.ListFileEvents(r.Context(), query)
	switch {
	case errors.Is(err, db.ErrInvalidValue):
		err = ErrInvalidParam
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		err = NewHTTPError(http.StatusRequestTimeout, http.StatusRequestTimeout, err.Error())
	}
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	JSONResponse(page, w)
}
