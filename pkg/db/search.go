package db

import (
	"context"
	"path"
	"strings"

	sq "github.com/Masterminds/squirrel"
)

type FileSearch struct {
	Query         string
	BucketID      int
	Directory     string
	FoldersOnly   bool
	Extensions    []string
	MinSize       *int64
	MaxSize       *int64
	ModifiedSince *int64 // Unix seconds, inclusive
	Offset        int
	Limit         int
}

type FileSearchPage struct {
	Items   []*File `json:"items"`
	HasMore bool    `json:"hasMore"`
}

var escapeLike = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// SearchFiles reads only the existing bucket index. Every term must occur in
// the bucket-relative path, with matches in the name ranked before ancestors.
func (s *sqliteDB) SearchFiles(ctx context.Context, search FileSearch) (FileSearchPage, error) {
	page := FileSearchPage{Items: []*File{}}
	text := strings.ReplaceAll(strings.TrimSpace(search.Query), `\`, "/")
	terms := strings.Fields(text)
	if len(terms) == 0 || len(terms) > 32 || len(text) > 4096 || strings.ContainsRune(text, 0) ||
		search.Limit < 1 || search.Limit > 100 || search.Offset < 0 || search.BucketID < 0 {
		return page, ErrInvalidValue
	}
	filesOnly := len(search.Extensions) > 0 || search.MinSize != nil || search.MaxSize != nil
	if (search.FoldersOnly && filesOnly) ||
		(search.MinSize != nil && search.MaxSize != nil && *search.MinSize > *search.MaxSize) {
		return page, ErrInvalidValue
	}
	query := sq.Select("id, bucket_id, name, directory, path, is_dir, size, mod_time, ext").
		From("files").Where("path <> '/'")
	if search.BucketID != 0 {
		query = query.Where(sq.Eq{"bucket_id": search.BucketID})
	}
	if dir := search.Directory; dir != "" && dir != "/" {
		if search.BucketID == 0 || !path.IsAbs(dir) || strings.ContainsRune(dir, 0) {
			return page, ErrInvalidValue
		}
		dir = strings.TrimSuffix(dir, "/")
		if dir == "" || path.Clean(dir) != dir {
			return page, ErrInvalidValue
		}
		// Same literal (bucket_id, path) range as IndexedSubtree, excluding dir itself.
		query = query.Where("path >= ? AND path < ?", dir+"/", dir+"0")
	}
	if search.FoldersOnly {
		query = query.Where("is_dir = 1")
	} else if filesOnly {
		query = query.Where("is_dir = 0")
	}
	if len(search.Extensions) > 0 {
		query = query.Where(sq.Eq{"ext COLLATE NOCASE": search.Extensions})
	}
	if search.MinSize != nil {
		query = query.Where("size >= ?", *search.MinSize)
	}
	if search.MaxSize != nil {
		query = query.Where("size <= ?", *search.MaxSize)
	}
	if search.ModifiedSince != nil {
		query = query.Where("unixepoch(mod_time) >= ?", *search.ModifiedSince)
	}

	var inName sq.And
	for _, term := range terms {
		pattern := "%" + escapeLike.Replace(term) + "%"
		query = query.Where("path LIKE ? ESCAPE '!'", pattern)
		inName = append(inName, sq.Expr("name LIKE ? ESCAPE '!'", pattern))
	}
	// The final pair is unique, so equal-ranked hits have stable page boundaries.
	query = query.OrderByClause(sq.Expr(`CASE WHEN name = ? COLLATE NOCASE THEN 0
		WHEN name LIKE ? ESCAPE '!' THEN 1 WHEN ? THEN 2 ELSE 3 END`,
		text, escapeLike.Replace(text)+"%", inName)).
		OrderBy("bucket_id", "path").Limit(uint64(search.Limit + 1)).Offset(uint64(search.Offset))
	statement, args, err := query.ToSql()
	if err != nil {
		return page, err
	}
	if err := s.db.SelectContext(ctx, &page.Items, statement, args...); err != nil {
		return page, err
	}
	if len(page.Items) > search.Limit {
		page.HasMore = true
		page.Items = page.Items[:search.Limit]
	}
	return page, nil
}
