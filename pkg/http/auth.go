package http

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

const (
	sessionCookie          = "fily_session"
	tokenTouchInterval     = 5 * time.Minute
	errAPIKeyInvalid       = "API 密钥无效或已过期"
	errAPIKeyForbidden     = "API 密钥无权访问此接口"
	errAPIKeyReadOnly      = "此 API 密钥仅具有只读权限"
	errAPIKeySessionOnly   = "仅限网页会话管理 API 密钥"
)

type authMethod string

const (
	authMethodSession authMethod = "session"
	authMethodBasic   authMethod = "basic"
	authMethodAPIKey  authMethod = "api_key"
)

type authContextKey struct{}

type authPrincipal struct {
	AccountID  int
	IsAdmin    bool
	Method     authMethod
	TokenID    int
	Permission string
}

func principalFromRequest(r *http.Request) (authPrincipal, bool) {
	p, ok := r.Context().Value(authContextKey{}).(authPrincipal)
	return p, ok
}

func isAPIKeyRequest(r *http.Request) bool {
	p, ok := principalFromRequest(r)
	return ok && p.Method == authMethodAPIKey
}

type apiKeyPolicy int

const (
	apiKeyDenied apiKeyPolicy = iota
	apiKeyRouterChecked
	apiKeyReadWrite
)

type Auth struct {
	accounts     *db.AccountStore
	desktop      *DesktopListener
	setupMu      sync.Mutex
	setupToken   string
	tokenTouches sync.Map // tokenID (int) -> last touched unix seconds (int64)
}

func NewAuth(accounts *db.AccountStore) *Auth { return &Auth{accounts: accounts} }

// SetSetupToken configures a one-time bootstrap secret required by POST /api/auth/setup.
func (a *Auth) SetSetupToken(token string) {
	a.setupMu.Lock()
	a.setupToken = strings.TrimSpace(token)
	a.setupMu.Unlock()
}

func (a *Auth) requiresSetupToken() bool {
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	return a.setupToken != ""
}

func (a *Auth) verifySetupToken(candidate string) bool {
	a.setupMu.Lock()
	expected := a.setupToken
	a.setupMu.Unlock()
	if expected == "" {
		return true
	}
	provided := strings.TrimSpace(candidate)
	if len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func (a *Auth) clearSetupToken() {
	a.setupMu.Lock()
	a.setupToken = ""
	a.setupMu.Unlock()
}

type authStatus struct {
	NeedsSetup         bool           `json:"needsSetup"`
	SetupTokenRequired bool           `json:"setupTokenRequired,omitempty"`
	Account            *db.Account    `json:"account"`
	Listen             *listenAddress `json:"listen,omitempty"`
	Restart            *restartTarget `json:"restart,omitempty"`
}

func (a *Auth) Routes() http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/status", a.status).Methods(http.MethodGet)
	r.HandleFunc("/setup", a.signIn(true)).Methods(http.MethodPost)
	r.HandleFunc("/login", a.signIn(false)).Methods(http.MethodPost)
	r.HandleFunc("/logout", a.logout).Methods(http.MethodPost)
	r.Handle("/tokens", a.requireSession(http.HandlerFunc(a.listTokens))).Methods(http.MethodGet)
	r.Handle("/tokens", a.requireSession(http.HandlerFunc(a.createToken))).Methods(http.MethodPost)
	r.Handle("/tokens/{id:[0-9]+}", a.requireSession(http.HandlerFunc(a.revokeToken))).Methods(http.MethodDelete)
	r.Handle("/s3-credentials", a.requireSession(http.HandlerFunc(a.listS3Credentials))).Methods(http.MethodGet)
	r.Handle("/s3-credentials", a.requireSession(http.HandlerFunc(a.createS3Credential))).Methods(http.MethodPost)
	r.Handle("/s3-credentials/{id:[0-9]+}", a.requireSession(http.HandlerFunc(a.revokeS3Credential))).Methods(http.MethodDelete)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if req.Method == http.MethodPost || req.Method == http.MethodDelete {
			if rejectCrossSite(w, req) {
				return
			}
		}
		if req.Method == http.MethodPost {
			mediaType, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
			if mediaType != "application/json" {
				jsonResponse(415, Error{Code: 415, Err: "请使用 JSON 提交"}, w)
				return
			}
		}
		r.ServeHTTP(w, req)
	})
}

func (a *Auth) sessionAccount(r *http.Request) (*db.Account, error) {
	cookie, err := r.Cookie(sessionCookie)
	if errors.Is(err, http.ErrNoCookie) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a.accounts.SessionAccount(cookie.Value)
}

func (a *Auth) status(w http.ResponseWriter, r *http.Request) {
	user, err := a.sessionAccount(r)
	state := authStatus{Account: user}
	if err == nil && user == nil {
		state.NeedsSetup, err = a.accounts.NeedsSetup()
		if state.NeedsSetup {
			state.SetupTokenRequired = a.requiresSetupToken()
		}
		if state.NeedsSetup && a.desktop != nil {
			state.Listen = newListenAddress(a.desktop.Addr().(*net.TCPAddr).AddrPort())
		}
	}
	if err != nil {
		authError(w, err)
		return
	}
	JSONResponse(state, w)
}

func (a *Auth) signIn(setup bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Username, Password string
			SetupToken         string `json:"setupToken"`
			Listen             *listenAddress
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		var user *db.Account
		var restart *restartTarget
		var err error
		if setup && a.desktop != nil {
			user, restart, err = a.setupDesktop(r, input.Username, input.Password, input.Listen)
		} else if setup {
			if !a.verifySetupToken(input.SetupToken) {
				jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: "初始化密钥无效，请从服务端日志或 FILY_SETUP_TOKEN 获取"}, w)
				return
			}
			user, err = a.accounts.CreateFirstAdmin(input.Username, input.Password)
			if err == nil {
				a.clearSetupToken()
			}
		} else {
			user, err = a.accounts.Authenticate(input.Username, input.Password)
		}
		if err != nil {
			authError(w, err)
			return
		}
		const lifetime = 7 * 24 * time.Hour
		token, err := a.accounts.NewSession(user.ID, time.Now().Add(lifetime))
		if err != nil {
			authError(w, err)
			return
		}
		setSessionCookie(w, r, token, int(lifetime.Seconds()))
		if restart != nil {
			w.Header().Set("Connection", "close")
		}
		JSONResponse(authStatus{Account: user, Restart: restart}, w)
	}
}

func (a *Auth) setupDesktop(r *http.Request, username, password string, listen *listenAddress) (*db.Account, *restartTarget, error) {
	// Never let an unauthenticated request restart an initialized workspace.
	empty, err := a.accounts.NeedsSetup()
	if err != nil {
		return nil, nil, err
	}
	if !empty {
		return nil, nil, db.ErrSetupComplete
	}
	addr := a.desktop.Addr().(*net.TCPAddr).AddrPort()
	if listen != nil {
		addr, err = listen.parse()
		if err != nil {
			return nil, nil, err
		}
	}
	var user *db.Account
	restart, err := a.desktop.restart(r, addr, func() error {
		var createErr error
		user, createErr = a.accounts.CreateFirstAdminWithAddress(username, password, addr)
		return createErr
	})
	return user, restart, err
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, MaxAge: maxAge,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := a.accounts.EndSession(c.Value); err != nil {
			authError(w, err)
			return
		}
	}
	setSessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (a *Auth) Protect(next http.Handler) http.Handler {
	return a.protectWithPolicy(next, false, apiKeyDenied)
}

func (a *Auth) ProtectAPI(next http.Handler) http.Handler {
	return a.protectWithPolicy(next, false, apiKeyRouterChecked)
}

func (a *Auth) ProtectFileAPI(next http.Handler) http.Handler {
	return a.protectWithPolicy(next, false, apiKeyReadWrite)
}

func (a *Auth) protect(next http.Handler, adminOnly bool) http.Handler {
	return a.protectWithPolicy(next, adminOnly, apiKeyDenied)
}

func bearerToken(r *http.Request) (string, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", false
	}
	scheme, rest, found := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return "", false
	}
	if !found {
		return "", true
	}
	return strings.TrimSpace(rest), true
}

func (a *Auth) touchToken(tokenID int) {
	now := time.Now().UTC()
	nowUnix := now.Unix()
	if prev, ok := a.tokenTouches.Load(tokenID); ok {
		if nowUnix-prev.(int64) < int64(tokenTouchInterval.Seconds()) {
			return
		}
	}
	a.tokenTouches.Store(tokenID, nowUnix)
	if err := a.accounts.TouchAPIToken(tokenID, now); err != nil {
		log.Error("update api token last_used_at: ", err)
	}
}

func (a *Auth) authenticateBearer(token string) (*authPrincipal, error) {
	if token == "" {
		return nil, db.ErrCredentials
	}
	authed, err := a.accounts.AuthenticateAPIToken(token)
	if err != nil {
		return nil, err
	}
	if authed == nil {
		return nil, db.ErrCredentials
	}
	a.touchToken(authed.Token.ID)
	return &authPrincipal{
		AccountID:  authed.Account.ID,
		IsAdmin:    authed.Account.IsAdmin,
		Method:     authMethodAPIKey,
		TokenID:    authed.Token.ID,
		Permission: authed.Token.Permission,
	}, nil
}

func (a *Auth) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if token, hasBearer := bearerToken(r); hasBearer {
			principal, err := a.authenticateBearer(token)
			if errors.Is(err, db.ErrCredentials) {
				jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: errAPIKeyInvalid}, w)
				return
			}
			if err != nil {
				authError(w, err)
				return
			}
			_ = principal
			jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeySessionOnly}, w)
			return
		}
		if rejectCrossSite(w, r) {
			return
		}
		user, err := a.sessionAccount(r)
		if err != nil {
			authError(w, err)
			return
		}
		if user == nil {
			jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "请先登录 Fily"}, w)
			return
		}
		principal := authPrincipal{AccountID: user.ID, IsAdmin: user.IsAdmin, Method: authMethodSession}
		ctx := context.WithValue(r.Context(), accountContextKey{}, user.ID)
		ctx = context.WithValue(ctx, authContextKey{}, principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *Auth) protectWithPolicy(next http.Handler, adminOnly bool, policy apiKeyPolicy) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		var principal *authPrincipal
		var err error
		if token, hasBearer := bearerToken(r); hasBearer {
			principal, err = a.authenticateBearer(token)
			if errors.Is(err, db.ErrCredentials) {
				jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: errAPIKeyInvalid}, w)
				return
			}
			if err != nil {
				authError(w, err)
				return
			}
		} else {
			if rejectCrossSite(w, r) {
				return
			}
			var user *db.Account
			var method authMethod
			if name, password, ok := r.BasicAuth(); ok {
				user, err = a.accounts.Authenticate(name, password)
				method = authMethodBasic
			} else {
				user, err = a.sessionAccount(r)
				method = authMethodSession
			}
			if user == nil && (err == nil || errors.Is(err, db.ErrCredentials)) {
				if strings.HasPrefix(r.URL.Path, "/webdav/") || strings.HasPrefix(r.URL.Path, "/debug/pprof") {
					w.Header().Set("WWW-Authenticate", `Basic realm="Fily", charset="UTF-8"`)
				}
				jsonResponse(401, Error{Code: 401, Err: "请先登录 Fily"}, w)
				return
			}
			if err != nil {
				authError(w, err)
				return
			}
			principal = &authPrincipal{AccountID: user.ID, IsAdmin: user.IsAdmin, Method: method}
		}
		if adminOnly && !principal.IsAdmin {
			jsonResponse(403, Error{Code: 403, Err: "仅管理员可以执行此操作"}, w)
			return
		}
		if principal.Method == authMethodAPIKey {
			switch policy {
			case apiKeyDenied:
				jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyForbidden}, w)
				return
			case apiKeyReadWrite:
				switch r.Method {
				case http.MethodGet, http.MethodHead:
					// Both read and write tokens may read files.
				case http.MethodPost, http.MethodPut, http.MethodDelete:
					if principal.Permission != db.TokenPermWrite {
						jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyReadOnly}, w)
						return
					}
				default:
					jsonResponse(http.StatusForbidden, Error{Code: http.StatusForbidden, Err: errAPIKeyForbidden}, w)
					return
				}
			case apiKeyRouterChecked:
				// Individual whitelisted routes inside APIService verify access.
			}
		}
		ctx := context.WithValue(r.Context(), accountContextKey{}, principal.AccountID)
		ctx = context.WithValue(ctx, authContextKey{}, *principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func rejectCrossSite(w http.ResponseWriter, r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if (site == "cross-site" || site == "same-site") && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		jsonResponse(403, Error{Code: 403, Err: "请求来源无效"}, w)
		return true
	}
	return false
}

func authError(w http.ResponseWriter, err error) {
	var code int
	var inputErr *Error
	switch {
	case errors.As(err, &inputErr):
		ErrorResponse(inputErr, w)
		return
	case errors.Is(err, db.ErrSetupComplete):
		code = http.StatusConflict
	case errors.Is(err, db.ErrCredentials):
		code = http.StatusUnauthorized
	case errors.Is(err, db.ErrUsername), errors.Is(err, db.ErrPassword),
		errors.Is(err, db.ErrTokenName), errors.Is(err, db.ErrTokenPermission), errors.Is(err, db.ErrTokenExpiry):
		code = http.StatusBadRequest
	case errors.Is(err, db.ErrTokenNotFound), errors.Is(err, db.ErrS3CredentialNotFound):
		code = http.StatusNotFound
	default:
		log.Error("account service: ", err)
		jsonResponse(500, Error{Code: 500, Err: "账户服务暂时不可用"}, w)
		return
	}
	jsonResponse(code, Error{Code: code, Err: err.Error()}, w)
}
