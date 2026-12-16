package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
)

const maxTokenExpiryDays = 3650

type createTokenRequest struct {
	Name          string `json:"name"`
	Permission    string `json:"permission"`
	ExpiresInDays *int   `json:"expiresInDays,omitempty"`
}

type createTokenResponse struct {
	Token string       `json:"token"`
	Item  *db.APIToken `json:"item"`
}

func (a *Auth) listTokens(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromRequest(r)
	if !ok {
		jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "请先登录 Fily"}, w)
		return
	}
	tokens, err := a.accounts.ListAPITokens(principal.AccountID)
	if err != nil {
		authError(w, err)
		return
	}
	JSONResponse(tokens, w)
}

func (a *Auth) createToken(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromRequest(r)
	if !ok {
		jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "请先登录 Fily"}, w)
		return
	}
	var input createTokenRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	var expiresAt *time.Time
	if input.ExpiresInDays != nil && *input.ExpiresInDays != 0 {
		days := *input.ExpiresInDays
		if days < 0 || days > maxTokenExpiryDays {
			authError(w, db.ErrTokenExpiry)
			return
		}
		exp := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour)
		expiresAt = &exp
	}
	item, plain, err := a.accounts.CreateAPIToken(principal.AccountID, input.Name, input.Permission, expiresAt)
	if err != nil {
		authError(w, err)
		return
	}
	jsonResponse(http.StatusCreated, createTokenResponse{Token: plain, Item: item}, w)
}

func (a *Auth) revokeToken(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromRequest(r)
	if !ok {
		jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "请先登录 Fily"}, w)
		return
	}
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	if err := a.accounts.RevokeAPIToken(principal.AccountID, id); err != nil {
		authError(w, err)
		return
	}
	a.tokenTouches.Delete(id)
	w.WriteHeader(http.StatusNoContent)
}
