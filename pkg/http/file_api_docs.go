package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg"
	"github.com/jerry-tao/fily/pkg/db"
)

type docParam struct {
	Name        string
	In          string // "path", "query", "header"
	Required    bool
	Type        string
	Enum        []string
	Description string
	Example     string
}

type docRequestBody struct {
	Required    bool
	ContentType string
	Description string
	Schema      map[string]any
}

type docResponse struct {
	Status      string
	Description string
	ContentType string
	Model       any  // Go struct/slice value whose schema is reflected automatically
	IsSlice     bool // wrap reflected Model in an array schema
}

type fileAPIRoute struct {
	Method      string
	Path        string // Path relative to /api for APIService routes; empty for /file/* routes
	FullPath    string
	OperationID string
	Tag         string
	Summary     string
	Description string
	Permission  string // db.TokenPermRead or db.TokenPermWrite
	Params      []docParam
	RequestBody *docRequestBody
	Responses   []docResponse
	Example     string
	Handler     func(*APIService) http.HandlerFunc
}

func searchTypeEnum() []string {
	types := make([]string, 0, len(searchExtensions)+1)
	types = append(types, "folder")
	for kind := range searchExtensions {
		types = append(types, kind)
	}
	slices.Sort(types)
	return types
}

// fileAPISpec is the single source of truth for both the APIService file-API
// whitelist registration and the auto-generated OpenAPI / Markdown / HTML docs.
func buildFileAPISpec() []fileAPIRoute {
	return []fileAPIRoute{
		{
			Method:      http.MethodGet,
			Path:        "/buckets",
			FullPath:    "/api/buckets",
			OperationID: "listBuckets",
			Tag:         "Buckets",
			Summary:     "List buckets",
			Description: "List all available storage buckets. When authenticated with an API key, host filesystem paths and backup targets are omitted.",
			Permission:  db.TokenPermRead,
			Responses: []docResponse{
				{Status: "200", Description: "List of buckets", ContentType: "application/json", Model: apiBucket{}, IsSlice: true},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/buckets"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.getBuckets },
		},
		{
			Method:      http.MethodGet,
			Path:        "/buckets/{id}",
			FullPath:    "/api/buckets/{id}",
			OperationID: "getBucket",
			Tag:         "Buckets",
			Summary:     "Get bucket details",
			Description: "Get metadata for a single bucket by ID. Host paths and backup targets are omitted for API key requests.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "id", In: "path", Required: true, Type: "integer", Description: "Bucket ID", Example: "1"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Bucket metadata", ContentType: "application/json", Model: apiBucket{}},
				{Status: "400", Description: "Invalid bucket ID", ContentType: "application/json", Model: Error{}},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/buckets/1"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.getBucket },
		},
		{
			Method:      http.MethodGet,
			Path:        "/buckets/{id}/file",
			FullPath:    "/api/buckets/{id}/file",
			OperationID: "getBucketFile",
			Tag:         "Files",
			Summary:     "Stat file or list directory by path",
			Description: "Returns metadata for a file or directory inside a bucket. For directories, the response includes child entries in the `files` array.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "id", In: "path", Required: true, Type: "integer", Description: "Bucket ID", Example: "1"},
				{Name: "file", In: "query", Required: true, Type: "string", Description: "Bucket-relative path (use `/` for bucket root)", Example: "/"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "File or directory metadata", ContentType: "application/json", Model: db.File{}},
				{Status: "400", Description: "Invalid parameter", ContentType: "application/json", Model: Error{}},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/buckets/1/file?file=/"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.fileInfoByPath },
		},
		{
			Method:      http.MethodGet,
			Path:        "/files/{id}",
			FullPath:    "/api/files/{id}",
			OperationID: "getFileById",
			Tag:         "Files",
			Summary:     "Stat file or list directory by file ID",
			Description: "Returns metadata for an indexed file or directory by its numeric file ID. For directories, child entries are populated in `files`.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "id", In: "path", Required: true, Type: "integer", Description: "Indexed file ID", Example: "42"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "File or directory metadata", ContentType: "application/json", Model: db.File{}},
				{Status: "400", Description: "Invalid file ID", ContentType: "application/json", Model: Error{}},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/files/42"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.fileInfo },
		},
		{
			Method:      http.MethodGet,
			Path:        "/search",
			FullPath:    "/api/search",
			OperationID: "searchFilesLegacy",
			Tag:         "Search",
			Summary:     "Quick filename search",
			Description: "Simple substring search across indexed files. For filtering and pagination, prefer `GET /api/search/files`.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "key", In: "query", Required: true, Type: "string", Description: "Search keyword", Example: "report"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Matching files", ContentType: "application/json", Model: db.File{}, IsSlice: true},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/search?key=report"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.search },
		},
		{
			Method:      http.MethodGet,
			Path:        "/search/files",
			FullPath:    "/api/search/files",
			OperationID: "searchFiles",
			Tag:         "Search",
			Summary:     "Search indexed files with filters and pagination",
			Description: "Searches the file index by whitespace-separated terms with optional bucket, directory, file type, size, modification time, and pagination filters.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "q", In: "query", Required: true, Type: "string", Description: "Search terms (all terms must match path)", Example: "invoice 2026"},
				{Name: "bucketId", In: "query", Required: false, Type: "integer", Description: "Restrict search to a single bucket ID", Example: "1"},
				{Name: "dir", In: "query", Required: false, Type: "string", Description: "Restrict search to a directory prefix (requires `bucketId`)", Example: "/documents"},
				{Name: "type", In: "query", Required: false, Type: "string", Enum: searchTypeEnum(), Description: "Filter by file category or `folder`"},
				{Name: "minSize", In: "query", Required: false, Type: "integer", Description: "Minimum file size in bytes"},
				{Name: "maxSize", In: "query", Required: false, Type: "integer", Description: "Maximum file size in bytes"},
				{Name: "modifiedSince", In: "query", Required: false, Type: "integer", Description: "Minimum modification time as Unix timestamp (seconds)"},
				{Name: "offset", In: "query", Required: false, Type: "integer", Description: "Result offset (default `0`)"},
				{Name: "limit", In: "query", Required: false, Type: "integer", Description: "Maximum items to return, 1–100 (default `50`)"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Paginated search results", ContentType: "application/json", Model: db.FileSearchPage{}},
				{Status: "400", Description: "Invalid query parameter", ContentType: "application/json", Model: Error{}},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/search/files?q=invoice&bucketId=1&limit=20"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.searchFiles },
		},
		{
			Method:      http.MethodGet,
			Path:        "/events",
			FullPath:    "/api/events",
			OperationID: "listFileEvents",
			Tag:         "Events",
			Summary:     "Poll file change events by cursor",
			Description: "Returns persisted file lifecycle events (`created`, `modified`, `deleted`, `moved`) across all sources (`web`, `api`, `webdav`, `watch`, `scan`, `music`, `duplicates`) in ascending cursor order. Pass `after=latest` on startup to obtain the current cursor without replaying older history; pass the returned `nextCursor` on subsequent polls. When `truncated` is `true`, older events before `after` were pruned and the client should resync.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "after", In: "query", Required: false, Type: "string", Description: "Event cursor (`0` or integer ID to read events with `id > after`, or `latest` to return the latest cursor with an empty `events` list)", Example: "0"},
				{Name: "bucketId", In: "query", Required: false, Type: "integer", Description: "Restrict events to a single bucket ID (matches destination or source bucket on `moved`)", Example: "1"},
				{Name: "dir", In: "query", Required: false, Type: "string", Description: "Restrict events to a directory subtree (requires `bucketId`)", Example: "/inbox"},
				{Name: "type", In: "query", Required: false, Type: "string", Description: "Comma-separated event types: `created`, `modified`, `deleted`, `moved`", Example: "created,modified"},
				{Name: "source", In: "query", Required: false, Type: "string", Description: "Comma-separated event sources: `web`, `api`, `webdav`, `watch`, `scan`, `music`, `duplicates`, `system`", Example: "api,watch"},
				{Name: "limit", In: "query", Required: false, Type: "integer", Description: "Maximum events to return, 1–500 (default `100`)", Example: "100"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Cursor-paginated file change events", ContentType: "application/json", Model: db.FileEventPage{}},
				{Status: "400", Description: "Invalid query parameter", ContentType: "application/json", Model: Error{}},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -H "Authorization: Bearer <TOKEN>" "{base}/api/events?after=0&bucketId=1&type=created,modified"`,
			Handler: func(s *APIService) http.HandlerFunc { return s.listFileEvents },
		},
		{
			Method:      http.MethodGet,
			FullPath:    "/file/{bucket}/{path}",
			OperationID: "downloadFile",
			Tag:         "Files",
			Summary:     "Download or preview file content",
			Description: "Downloads raw file content with Range support, or returns an inline preview when `preview=1` (images, videos, PDFs, and UTF-8/UTF-16 text up to 256 KB).",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "bucket", In: "path", Required: true, Type: "string", Description: "Bucket name", Example: "docs"},
				{Name: "path", In: "path", Required: true, Type: "string", Description: "File path inside the bucket", Example: "notes/readme.md"},
				{Name: "preview", In: "query", Required: false, Type: "string", Enum: []string{"1"}, Description: "Set to `1` for inline preview instead of attachment download"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "File content stream", ContentType: "application/octet-stream"},
				{Status: "206", Description: "Partial content for Range requests", ContentType: "application/octet-stream"},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
				{Status: "404", Description: "File not found"},
				{Status: "503", Description: "Bucket offline"},
			},
			Example: `curl -L -H "Authorization: Bearer <TOKEN>" -o readme.md "{base}/file/docs/notes/readme.md"`,
		},
		{
			Method:      http.MethodHead,
			FullPath:    "/file/{bucket}/{path}",
			OperationID: "headFile",
			Tag:         "Files",
			Summary:     "Check file headers",
			Description: "Returns HTTP headers (`Content-Length`, `Last-Modified`, `Content-Disposition`) without transferring the file body.",
			Permission:  db.TokenPermRead,
			Params: []docParam{
				{Name: "bucket", In: "path", Required: true, Type: "string", Description: "Bucket name", Example: "docs"},
				{Name: "path", In: "path", Required: true, Type: "string", Description: "File path inside the bucket", Example: "notes/readme.md"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "File exists"},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
				{Status: "404", Description: "File not found"},
			},
			Example: `curl -I -H "Authorization: Bearer <TOKEN>" "{base}/file/docs/notes/readme.md"`,
		},
		{
			Method:      http.MethodPost,
			FullPath:    "/file/",
			OperationID: "mutateFile",
			Tag:         "Files",
			Summary:     "Upload file, create directory, copy, move, or rename",
			Description: "Performs file write operations under a bucket. By default uploads a multipart file (`file` form field) to the target virtual path `/{bucket}/{path}`. Pass `dir` to create a directory, `copy` with `source` to copy, `move` with `source` to move into an existing target directory, or `rename` with `source` to rename within the same directory.",
			Permission:  db.TokenPermWrite,
			Params: []docParam{
				{Name: "file", In: "query", Required: true, Type: "string", Description: "Target virtual path `/{bucket}/{path}` (for `move`, the existing destination directory `/{bucket}` or `/{bucket}/{dir}`)", Example: "/docs/notes/new.txt"},
				{Name: "overwrite", In: "query", Required: false, Type: "string", Enum: []string{"1"}, Description: "Upload only: set to `1` to overwrite an existing file (otherwise returns `409`)"},
				{Name: "dir", In: "query", Required: false, Type: "string", Description: "Present to create directory at `file` instead of uploading"},
				{Name: "copy", In: "query", Required: false, Type: "string", Description: "Present to copy `source` to `file`"},
				{Name: "move", In: "query", Required: false, Type: "string", Description: "Present to move `source` into existing destination directory `file`"},
				{Name: "async", In: "query", Required: false, Type: "string", Enum: []string{"1"}, Description: "Move only: set to `1` to return `202` with a background transfer task when moving across filesystems"},
				{Name: "rename", In: "query", Required: false, Type: "string", Description: "Present to rename `source` to exact target path `file` within the same directory"},
				{Name: "source", In: "query", Required: false, Type: "string", Description: "Source virtual path `/{bucket}/{path}` (required for `copy`, `move`, and `rename`)"},
				{Name: "Content-Checksum", In: "header", Required: false, Type: "string", Description: "Optional hex-encoded checksum to verify uploaded content"},
			},
			RequestBody: &docRequestBody{
				Required:    false,
				ContentType: "multipart/form-data",
				Description: "Required for file uploads (omit when using `dir`, `copy`, `move`, or `rename`).",
				Schema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"file": map[string]any{
							"type":        "string",
							"format":      "binary",
							"description": "File binary payload",
						},
					},
					"required": []string{"file"},
				},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Operation succeeded"},
				{Status: "202", Description: "Cross-device move started in background (when `move` and `async=1` are set)"},
				{Status: "400", Description: "Invalid path, name, or incomplete multipart upload", ContentType: "application/json", Model: Error{}},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
				{Status: "403", Description: "API key is read-only or path is protected", ContentType: "application/json", Model: Error{}},
				{Status: "404", Description: "Source entry or target directory not found", ContentType: "application/json", Model: Error{}},
				{Status: "409", Description: "Target already exists or bucket is offline", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -X POST -H "Authorization: Bearer <TOKEN>" -F "file=@local.txt" "{base}/file/?file=/docs/local.txt&overwrite=1"`,
		},
		{
			Method:      http.MethodPut,
			FullPath:    "/file/",
			OperationID: "mutateFilePut",
			Tag:         "Files",
			Summary:     "Upload file, create directory, copy, move, or rename (PUT alias)",
			Description: "Identical to `POST /file/`.",
			Permission:  db.TokenPermWrite,
			Params: []docParam{
				{Name: "file", In: "query", Required: true, Type: "string", Description: "Target virtual path `/{bucket}/{path}`", Example: "/docs/notes/new.txt"},
				{Name: "overwrite", In: "query", Required: false, Type: "string", Enum: []string{"1"}, Description: "Set to `1` to overwrite an existing file"},
			},
			RequestBody: &docRequestBody{
				Required:    false,
				ContentType: "multipart/form-data",
				Description: "Multipart file payload.",
				Schema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"file": map[string]any{
							"type":   "string",
							"format": "binary",
						},
					},
					"required": []string{"file"},
				},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Operation succeeded"},
				{Status: "202", Description: "Cross-device move started in background (when `move` and `async=1` are set)"},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
				{Status: "403", Description: "API key is read-only", ContentType: "application/json", Model: Error{}},
				{Status: "409", Description: "Target file already exists"},
			},
			Example: `curl -X PUT -H "Authorization: Bearer <TOKEN>" -F "file=@local.txt" "{base}/file/?file=/docs/local.txt&overwrite=1"`,
		},
		{
			Method:      http.MethodDelete,
			FullPath:    "/file/{bucket}/{path}",
			OperationID: "deleteFile",
			Tag:         "Files",
			Summary:     "Delete file or directory",
			Description: "Permanently deletes the specified file or directory recursively inside a bucket.",
			Permission:  db.TokenPermWrite,
			Params: []docParam{
				{Name: "bucket", In: "path", Required: true, Type: "string", Description: "Bucket name", Example: "docs"},
				{Name: "path", In: "path", Required: true, Type: "string", Description: "File or directory path inside the bucket", Example: "notes/old.txt"},
			},
			Responses: []docResponse{
				{Status: "200", Description: "Deleted"},
				{Status: "400", Description: "Invalid path"},
				{Status: "401", Description: "Missing or invalid API key", ContentType: "application/json", Model: Error{}},
				{Status: "403", Description: "API key is read-only", ContentType: "application/json", Model: Error{}},
			},
			Example: `curl -X DELETE -H "Authorization: Bearer <TOKEN>" "{base}/file/docs/notes/old.txt"`,
		},
	}
}

type schemaBuilder struct {
	schemas map[string]map[string]any
}

func newSchemaBuilder() *schemaBuilder {
	return &schemaBuilder{schemas: make(map[string]map[string]any)}
}

var (
	timeType      = reflect.TypeOf(time.Time{})
	byteSliceType = reflect.TypeOf([]byte(nil))
)

func (b *schemaBuilder) schemaFor(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}
	}
	if t == byteSliceType {
		return map[string]any{"type": "string", "format": "byte"}
	}
	switch t.Kind() {
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return map[string]any{"type": "integer"}
	case reflect.Int64, reflect.Uint64:
		return map[string]any{"type": "integer", "format": "int64"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Slice, reflect.Array:
		return map[string]any{
			"type":  "array",
			"items": b.schemaFor(t.Elem()),
		}
	case reflect.Struct:
		name := schemaName(t)
		if name == "" {
			return b.buildStructSchema(t)
		}
		if _, exists := b.schemas[name]; !exists {
			// Register placeholder before recursing so self-referential structs (e.g. db.File) terminate.
			b.schemas[name] = map[string]any{}
			b.schemas[name] = b.buildStructSchema(t)
		}
		return map[string]any{"$ref": "#/components/schemas/" + name}
	default:
		return map[string]any{"type": "object"}
	}
}

func schemaName(t reflect.Type) string {
	name := t.Name()
	if name == "apiBucket" {
		return "Bucket"
	}
	return name
}

func (b *schemaBuilder) buildStructSchema(t reflect.Type) map[string]any {
	props := make(map[string]any)
	required := make([]string, 0)
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if name == "" {
			name = field.Name
		}
		omitEmpty := strings.Contains(opts, "omitempty")
		props[name] = b.schemaFor(field.Type)
		if !omitEmpty && field.Type.Kind() != reflect.Ptr && field.Type.Kind() != reflect.Slice {
			required = append(required, name)
		}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func requestOrigin(r *http.Request) string {
	if r == nil || r.Host == "" {
		return "http://127.0.0.1:8000"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "https" || proto == "http" {
		scheme = proto
	}
	return scheme + "://" + r.Host
}

func buildOpenAPIDocument(serverURL string) map[string]any {
	spec := buildFileAPISpec()
	builder := newSchemaBuilder()
	paths := make(map[string]map[string]any)

	for _, route := range spec {
		pathItem, ok := paths[route.FullPath]
		if !ok {
			pathItem = make(map[string]any)
			paths[route.FullPath] = pathItem
		}

		params := make([]map[string]any, 0, len(route.Params))
		for _, p := range route.Params {
			schema := map[string]any{"type": p.Type}
			if len(p.Enum) > 0 {
				schema["enum"] = p.Enum
			}
			entry := map[string]any{
				"name":        p.Name,
				"in":          p.In,
				"required":    p.Required,
				"description": p.Description,
				"schema":      schema,
			}
			if p.Example != "" {
				entry["example"] = p.Example
			}
			params = append(params, entry)
		}

		responses := make(map[string]any, len(route.Responses))
		for _, resp := range route.Responses {
			entry := map[string]any{"description": resp.Description}
			if resp.ContentType != "" {
				media := map[string]any{}
				if resp.Model != nil {
					s := builder.schemaFor(reflect.TypeOf(resp.Model))
					if resp.IsSlice {
						s = map[string]any{"type": "array", "items": s}
					}
					media["schema"] = s
				} else if resp.ContentType == "application/octet-stream" {
					media["schema"] = map[string]any{"type": "string", "format": "binary"}
				}
				entry["content"] = map[string]any{resp.ContentType: media}
			}
			responses[resp.Status] = entry
		}

		op := map[string]any{
			"operationId":  route.OperationID,
			"tags":         []string{route.Tag},
			"summary":      route.Summary,
			"description":  route.Description,
			"x-permission": route.Permission,
			"security":     []map[string][]string{{"BearerAuth": {route.Permission}}},
			"responses":    responses,
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if route.RequestBody != nil {
			op["requestBody"] = map[string]any{
				"required":    route.RequestBody.Required,
				"description": route.RequestBody.Description,
				"content": map[string]any{
					route.RequestBody.ContentType: map[string]any{
						"schema": route.RequestBody.Schema,
					},
				},
			}
		}
		pathItem[strings.ToLower(route.Method)] = op
	}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "Fily File API",
			"version": pkg.Version,
			"description": "Programmatic file access API for scripts and MCP clients. " +
				"Create an API key in Settings -> API Keys with either `read` or `write` permission " +
				"and pass it in the `Authorization: Bearer <token>` header. Non-file APIs (photos, music, media, system settings, sync keys, and token management) are excluded.",
		},
		"servers": []map[string]any{
			{"url": serverURL},
		},
		"paths": paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"BearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "fily_<token>",
					"description":  "Personal API key created in Fily Settings -> API Keys (`read` or `write`).",
				},
			},
			"schemas": builder.schemas,
		},
	}
}

func renderFileAPIMarkdown(serverURL string) string {
	spec := buildFileAPISpec()
	builder := newSchemaBuilder()
	for _, route := range spec {
		for _, resp := range route.Responses {
			if resp.Model != nil {
				builder.schemaFor(reflect.TypeOf(resp.Model))
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Fily File API (v%s)\n\n", pkg.Version)
	fmt.Fprintf(&b, "- **Base URL**: `%s`\n", serverURL)
	fmt.Fprintf(&b, "- **OpenAPI 3.1**: `%s/api/openapi.json`\n", serverURL)
	fmt.Fprintf(&b, "- **Authentication**: `Authorization: Bearer <API_TOKEN>`\n")
	fmt.Fprintf(&b, "- **Permissions**: `read` (buckets, listings, search, events, download/preview) · `write` (includes `read` plus upload, mkdir, copy, move, rename, delete)\n")
	fmt.Fprintf(&b, "- **Scope**: File APIs only. System settings, sync keys, audit logs, token management, WebDAV, and media libraries are not accessible with API keys.\n\n")

	fmt.Fprintf(&b, "## Endpoints\n\n")
	for _, route := range spec {
		fmt.Fprintf(&b, "### `%s %s` — %s\n\n", route.Method, route.FullPath, route.Summary)
		fmt.Fprintf(&b, "- **Permission**: `%s`\n", route.Permission)
		fmt.Fprintf(&b, "- **Operation ID**: `%s`\n\n", route.OperationID)
		fmt.Fprintf(&b, "%s\n\n", route.Description)

		if len(route.Params) > 0 {
			fmt.Fprintf(&b, "| Parameter | In | Type | Required | Description |\n")
			fmt.Fprintf(&b, "| --- | --- | --- | --- | --- |\n")
			for _, p := range route.Params {
				req := "no"
				if p.Required {
					req = "yes"
				}
				typ := p.Type
				if len(p.Enum) > 0 {
					typ += " (" + strings.Join(p.Enum, " \\| ") + ")"
				}
				fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n", p.Name, p.In, typ, req, p.Description)
			}
			b.WriteString("\n")
		}

		if route.RequestBody != nil {
			fmt.Fprintf(&b, "**Request Body** (`%s`): %s\n\n", route.RequestBody.ContentType, route.RequestBody.Description)
		}

		if len(route.Responses) > 0 {
			fmt.Fprintf(&b, "**Responses**:\n")
			for _, resp := range route.Responses {
				extra := ""
				if resp.Model != nil {
					name := schemaName(reflect.TypeOf(resp.Model))
					if resp.IsSlice {
						extra = fmt.Sprintf(" (`%s[]`)", name)
					} else {
						extra = fmt.Sprintf(" (`%s`)", name)
					}
				}
				fmt.Fprintf(&b, "- `%s`: %s%s\n", resp.Status, resp.Description, extra)
			}
			b.WriteString("\n")
		}

		if route.Example != "" {
			example := strings.ReplaceAll(route.Example, "{base}", serverURL)
			fmt.Fprintf(&b, "```sh\n%s\n```\n\n", example)
		}
	}

	schemaNames := make([]string, 0, len(builder.schemas))
	for name := range builder.schemas {
		schemaNames = append(schemaNames, name)
	}
	sort.Strings(schemaNames)

	fmt.Fprintf(&b, "## Data Models\n\n")
	for _, name := range schemaNames {
		raw, _ := json.MarshalIndent(builder.schemas[name], "", "  ")
		fmt.Fprintf(&b, "### `%s`\n\n```json\n%s\n```\n\n", name, string(raw))
	}
	return b.String()
}

type htmlDocSchema struct {
	Name string
	JSON string
}

type htmlDocRoute struct {
	fileAPIRoute
	ResolvedExample string
}

type htmlDocView struct {
	Version   string
	ServerURL string
	Routes    []htmlDocRoute
	Schemas   []htmlDocSchema
}

var fileAPIDocsHTML = htmltemplate.Must(htmltemplate.New("file-api-docs").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Fily File API Docs</title>
  <style>
    :root {
      --bg: #f6f8f5;
      --card: #ffffff;
      --ink: #1e2a23;
      --muted: #5a6960;
      --line: #dfe5de;
      --green: #2b6a48;
      --pale: #ebf3ee;
      --warn-bg: #f6efe1;
      --warn-ink: #745525;
      --danger-bg: #f8eae6;
      --danger-ink: #85372e;
      --code-bg: #f2f5f1;
    }
    * { box-sizing: border-box; }
    body { margin: 0; font: 14px/1.6 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: var(--bg); color: var(--ink); }
    main { max-width: 960px; margin: 0 auto; padding: 32px 20px 64px; display: grid; gap: 20px; }
    header { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
    h1 { margin: 0; font-size: 24px; letter-spacing: -0.02em; }
    h2 { margin: 0 0 12px; font-size: 16px; }
    p { margin: 0; color: var(--muted); }
    .links { display: flex; flex-wrap: wrap; gap: 8px; }
    .links a { display: inline-flex; align-items: center; padding: 6px 12px; border-radius: 7px; border: 1px solid var(--line); background: var(--card); color: var(--green); text-decoration: none; font-weight: 550; font-size: 13px; }
    .links a:hover { background: var(--pale); }
    .card { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 20px; display: grid; gap: 12px; }
    .kv { display: flex; flex-wrap: wrap; gap: 8px 20px; font-size: 13px; color: var(--muted); }
    .kv code, code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; background: var(--code-bg); padding: 2px 6px; border-radius: 5px; color: var(--ink); }
    .ep-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
    .method { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; font-weight: 700; padding: 3px 8px; border-radius: 6px; background: var(--pale); color: var(--green); }
    .method.POST, .method.PUT { background: var(--warn-bg); color: var(--warn-ink); }
    .method.DELETE { background: var(--danger-bg); color: var(--danger-ink); }
    .path { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 14px; font-weight: 600; }
    .perm { margin-left: auto; font-size: 12px; font-weight: 600; padding: 2px 9px; border-radius: 20px; background: var(--pale); color: var(--green); }
    .perm.write { background: var(--warn-bg); color: var(--warn-ink); }
    table { width: 100%; border-collapse: collapse; font-size: 13px; }
    th, td { text-align: left; padding: 8px 10px; border-top: 1px solid var(--line); vertical-align: top; }
    th { color: var(--muted); font-weight: 600; border-top: 0; }
    pre { margin: 0; padding: 12px; border-radius: 8px; background: var(--code-bg); overflow-x: auto; font-size: 12px; line-height: 1.5; }
    pre code { background: transparent; padding: 0; }
    .resp-list { display: flex; flex-wrap: wrap; gap: 8px; }
    .resp { font-size: 12px; padding: 4px 9px; border-radius: 6px; background: var(--code-bg); color: var(--muted); }
    .resp strong { color: var(--ink); margin-right: 4px; }
    details summary { cursor: pointer; font-weight: 600; font-size: 13px; }
  </style>
</head>
<body>
<main>
  <header>
    <div>
      <h1>Fily File API <small style="font-weight:500;color:var(--muted);font-size:14px;">v{{.Version}}</small></h1>
      <p>Auto-generated directly from the running Fily backend.</p>
    </div>
    <nav class="links">
      <a href="/api/openapi.json">OpenAPI 3.1 JSON</a>
      <a href="/api/docs.md">Markdown (MCP / LLM)</a>
    </nav>
  </header>

  <section class="card">
    <h2>Authentication &amp; Scope</h2>
    <div class="kv">
      <span>Base URL: <code>{{.ServerURL}}</code></span>
      <span>Header: <code>Authorization: Bearer &lt;API_TOKEN&gt;</code></span>
    </div>
    <p>Create keys in <strong>Settings &rarr; API Keys</strong> with <code>read</code> or <code>write</code> permission. API keys only access file endpoints and never expose bucket host paths, system settings, sync keys, audit logs, WebDAV, or media libraries.</p>
  </section>

  {{range .Routes}}
  <section class="card">
    <div class="ep-head">
      <span class="method {{.Method}}">{{.Method}}</span>
      <span class="path">{{.FullPath}}</span>
      <span class="perm {{.Permission}}">{{.Permission}}</span>
    </div>
    <strong>{{.Summary}}</strong>
    <p>{{.Description}}</p>
    {{if .Params}}
    <table>
      <thead><tr><th>Parameter</th><th>In</th><th>Type</th><th>Required</th><th>Description</th></tr></thead>
      <tbody>
      {{range .Params}}
        <tr>
          <td><code>{{.Name}}</code></td>
          <td>{{.In}}</td>
          <td><code>{{.Type}}</code>{{if .Enum}} {{range $i, $v := .Enum}}{{if $i}} | {{end}}<code>{{$v}}</code>{{end}}{{end}}</td>
          <td>{{if .Required}}yes{{else}}no{{end}}</td>
          <td>{{.Description}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
    {{end}}
    {{if .RequestBody}}
    <p><strong>Request Body</strong> (<code>{{.RequestBody.ContentType}}</code>): {{.RequestBody.Description}}</p>
    {{end}}
    <div class="resp-list">
      {{range .Responses}}
      <span class="resp"><strong>{{.Status}}</strong>{{.Description}}</span>
      {{end}}
    </div>
    {{if .ResolvedExample}}
    <pre><code>{{.ResolvedExample}}</code></pre>
    {{end}}
  </section>
  {{end}}

  <section class="card">
    <h2>Data Models</h2>
    {{range .Schemas}}
    <details>
      <summary>{{.Name}}</summary>
      <pre style="margin-top:8px;"><code>{{.JSON}}</code></pre>
    </details>
    {{end}}
  </section>
</main>
</body>
</html>
`))

func renderFileAPIDocsHTML(serverURL string) ([]byte, error) {
	spec := buildFileAPISpec()
	builder := newSchemaBuilder()
	routes := make([]htmlDocRoute, 0, len(spec))
	for _, route := range spec {
		for _, resp := range route.Responses {
			if resp.Model != nil {
				builder.schemaFor(reflect.TypeOf(resp.Model))
			}
		}
		routes = append(routes, htmlDocRoute{
			fileAPIRoute:    route,
			ResolvedExample: strings.ReplaceAll(route.Example, "{base}", serverURL),
		})
	}
	names := make([]string, 0, len(builder.schemas))
	for name := range builder.schemas {
		names = append(names, name)
	}
	sort.Strings(names)
	schemas := make([]htmlDocSchema, 0, len(names))
	for _, name := range names {
		raw, err := json.MarshalIndent(builder.schemas[name], "", "  ")
		if err != nil {
			return nil, err
		}
		schemas = append(schemas, htmlDocSchema{Name: name, JSON: string(raw)})
	}
	var buf bytes.Buffer
	err := fileAPIDocsHTML.Execute(&buf, htmlDocView{
		Version:   pkg.Version,
		ServerURL: serverURL,
		Routes:    routes,
		Schemas:   schemas,
	})
	return buf.Bytes(), err
}

func wantsMarkdown(r *http.Request) bool {
	if strings.EqualFold(r.URL.Query().Get("format"), "md") || strings.EqualFold(r.URL.Query().Get("format"), "markdown") {
		return true
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/markdown") || (strings.Contains(accept, "text/plain") && !strings.Contains(accept, "text/html"))
}

// RegisterFileAPIDocs exposes public, auto-generated File API documentation:
//   - GET /api/openapi.json (OpenAPI 3.1 JSON)
//   - GET /api/docs.md      (Markdown)
//   - GET /api/docs         (HTML for browsers, Markdown if Accept: text/markdown or ?format=md)
func (s *Service) RegisterFileAPIDocs() {
	s.router.HandleFunc("/api/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(buildOpenAPIDocument(requestOrigin(r)))
	}).Methods(http.MethodGet)

	serveMarkdown := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write([]byte(renderFileAPIMarkdown(requestOrigin(r))))
	}
	s.router.HandleFunc("/api/docs.md", serveMarkdown).Methods(http.MethodGet)

	s.router.HandleFunc("/api/docs", func(w http.ResponseWriter, r *http.Request) {
		if wantsMarkdown(r) {
			serveMarkdown(w, r)
			return
		}
		page, err := renderFileAPIDocsHTML(requestOrigin(r))
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(page)
	}).Methods(http.MethodGet)
}
