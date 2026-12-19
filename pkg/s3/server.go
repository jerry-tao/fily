package s3

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/rclone/gofakes3"
	"github.com/rclone/gofakes3/signature"
)

const credentialTouchInterval = 5 * time.Minute

type ownerContextKey struct{}

// Server wraps gofakes3 with Fily's dynamic SigV4 authentication, read/write
// permission enforcement, audit actor propagation, and browser-friendly CORS.
type Server struct {
	accounts    *db.AccountStore
	backend     *Backend
	faker       *gofakes3.GoFakeS3
	handler     http.Handler
	corsOrigins []string
	touches     sync.Map // credentialID (int) -> last touched unix seconds (int64)
}

type Config struct {
	CORSOrigins string // comma-separated origins, or "*" (default)
}

func NewServer(database db.Database, files fs.FileSystem, transfers TransferChecker, cfg Config) *Server {
	backend := NewBackend(database, files, transfers)
	faker := gofakes3.New(
		backend,
		gofakes3.WithoutVersioning(),
		gofakes3.WithIntegrityCheck(true),
		gofakes3.WithUploadOwner(func(ctx context.Context) string {
			if owner, ok := ctx.Value(ownerContextKey{}).(string); ok {
				return owner
			}
			return ""
		}),
	)

	s := &Server{
		accounts:    database.Accounts(),
		backend:     backend,
		faker:       faker,
		corsOrigins: parseCORSOrigins(cfg.CORSOrigins),
	}
	s.handler = s.corsMiddleware(s.authMiddleware(faker.Server()))
	return s
}

func (s *Server) Backend() *Backend {
	return s.backend
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func parseCORSOrigins(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" {
		return []string{"*"}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{"*"}
	}
	return out
}

func (s *Server) allowOrigin(origin string) string {
	for _, allowed := range s.corsOrigins {
		if allowed == "*" {
			return "*"
		}
		if origin != "" && strings.EqualFold(allowed, origin) {
			return origin
		}
	}
	return ""
}

func (s *Server) applyCORSHeaders(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	allowed := s.allowOrigin(origin)
	if allowed == "" {
		w.Header().Del("Access-Control-Allow-Origin")
		w.Header().Del("Access-Control-Allow-Methods")
		w.Header().Del("Access-Control-Allow-Headers")
		w.Header().Del("Access-Control-Expose-Headers")
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", allowed)
	if allowed != "*" {
		w.Header().Set("Vary", "Origin")
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, PUT, POST, DELETE, OPTIONS")
	reqHeaders := strings.TrimSpace(r.Header.Get("Access-Control-Request-Headers"))
	if reqHeaders != "" {
		w.Header().Set("Access-Control-Allow-Headers", reqHeaders)
	} else {
		w.Header().Set("Access-Control-Allow-Headers", "*")
	}
	w.Header().Set("Access-Control-Expose-Headers", "ETag, x-amz-request-id, x-amz-id-2, Content-Length, Content-Type, Accept-Ranges, Content-Range")
	w.Header().Set("Access-Control-Max-Age", "3600")
}

type corsResponseWriter struct {
	http.ResponseWriter
	req         *http.Request
	apply       func(http.ResponseWriter, *http.Request)
	wroteHeader bool
}

func (c *corsResponseWriter) WriteHeader(code int) {
	if !c.wroteHeader {
		c.wroteHeader = true
		c.apply(c.ResponseWriter, c.req)
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *corsResponseWriter) Write(p []byte) (int, error) {
	if !c.wroteHeader {
		c.WriteHeader(http.StatusOK)
	}
	return c.ResponseWriter.Write(p)
}

func (c *corsResponseWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			s.applyCORSHeaders(w, r)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		cw := &corsResponseWriter{ResponseWriter: w, req: r, apply: s.applyCORSHeaders}
		next.ServeHTTP(cw, r)
	})
}

func (s *Server) touchCredential(credID int) {
	now := time.Now().UTC()
	nowUnix := now.Unix()
	if prev, ok := s.touches.Load(credID); ok {
		if nowUnix-prev.(int64) < int64(credentialTouchInterval.Seconds()) {
			return
		}
	}
	s.touches.Store(credID, nowUnix)
	if err := s.accounts.TouchS3Credential(credID, now); err != nil {
		log.Error("update s3 credential last_used_at: ", err)
	}
}

func isWriteMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var authed *db.AuthenticatedS3Credential
		var lookupErr error

		lookup := func(accessKey string) (string, bool) {
			cred, err := s.accounts.AuthenticateS3Credential(accessKey)
			if err != nil {
				lookupErr = err
				return "", false
			}
			if cred == nil {
				return "", false
			}
			authed = cred
			return cred.Credential.SecretAccessKey, true
		}

		if result := signature.V4SignVerifyWithLookup(r, lookup); result != signature.ErrNone {
			if lookupErr != nil {
				log.Error("s3 credential lookup: ", lookupErr)
				writeS3AuthError(w, r, http.StatusInternalServerError, "InternalError", "We encountered an internal error. Please try again.")
				return
			}
			resp := signature.GetAPIError(result)
			writeS3AuthError(w, r, resp.HTTPStatusCode, resp.Code, resp.Description)
			return
		}

		if authed == nil {
			writeS3AuthError(w, r, http.StatusForbidden, "AccessDenied", "Access Denied")
			return
		}

		// Guard against unsigned x-amz-copy-source injection on presigned PUT requests.
		if r.Header.Get("Authorization") == "" && r.URL.Query().Get("X-Amz-Signature") != "" && r.Header.Get("X-Amz-Copy-Source") != "" {
			signed := strings.ToLower(r.URL.Query().Get("X-Amz-SignedHeaders"))
			if !strings.Contains(";"+signed+";", ";x-amz-copy-source;") {
				writeS3AuthError(w, r, http.StatusForbidden, "AccessDenied", "x-amz-copy-source must be signed on presigned requests")
				return
			}
		}

		if isWriteMethod(r.Method) && authed.Credential.Permission != db.TokenPermWrite {
			writeS3AuthError(w, r, http.StatusForbidden, "AccessDenied", "This S3 credential has read-only permission")
			return
		}

		s.touchCredential(authed.Credential.ID)

		ctx := withActor(r.Context(), audit.Actor{
			Source:    "s3",
			AccountID: authed.Account.ID,
			TokenID:   authed.Credential.ID,
		})
		ctx = context.WithValue(ctx, ownerContextKey{}, strconv.Itoa(authed.Account.ID))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func writeS3AuthError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, code, message)
}
