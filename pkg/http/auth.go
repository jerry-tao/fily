package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

const sessionCookie = "fily_session"

type Auth struct{ accounts *db.AccountStore }

func NewAuth(accounts *db.AccountStore) *Auth { return &Auth{accounts} }

type authStatus struct {
	NeedsSetup bool        `json:"needsSetup"`
	Account    *db.Account `json:"account"`
}

func (a *Auth) Routes() http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/status", a.status).Methods(http.MethodGet)
	r.HandleFunc("/setup", a.signIn(a.accounts.CreateFirstAdmin)).Methods(http.MethodPost)
	r.HandleFunc("/login", a.signIn(a.accounts.Authenticate)).Methods(http.MethodPost)
	r.HandleFunc("/logout", a.logout).Methods(http.MethodPost)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if req.Method == http.MethodPost {
			if rejectCrossSite(w, req) {
				return
			}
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
	}
	if err != nil {
		authError(w, err)
		return
	}
	JSONResponse(state, w)
}

func (a *Auth) signIn(check func(string, string) (*db.Account, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Username, Password string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
			ErrorResponse(ErrInvalidParam, w)
			return
		}
		user, err := check(input.Username, input.Password)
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
		JSONResponse(authStatus{Account: user}, w)
	}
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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if rejectCrossSite(w, r) {
			return
		}
		var user *db.Account
		var err error
		if name, password, ok := r.BasicAuth(); ok {
			user, err = a.accounts.Authenticate(name, password)
		} else {
			user, err = a.sessionAccount(r)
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
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountContextKey{}, user.ID)))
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
	switch {
	case errors.Is(err, db.ErrSetupComplete):
		code = http.StatusConflict
	case errors.Is(err, db.ErrCredentials):
		code = http.StatusUnauthorized
	case errors.Is(err, db.ErrUsername), errors.Is(err, db.ErrPassword):
		code = http.StatusBadRequest
	default:
		log.Error("account service: ", err)
		jsonResponse(500, Error{Code: 500, Err: "账户服务暂时不可用"}, w)
		return
	}
	jsonResponse(code, Error{Code: code, Err: err.Error()}, w)
}
