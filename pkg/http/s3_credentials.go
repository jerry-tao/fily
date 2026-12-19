package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/jerry-tao/fily/pkg/db"
)

type createS3CredentialResponse struct {
	AccessKeyID     string           `json:"accessKeyId"`
	SecretAccessKey string           `json:"secretAccessKey"`
	Item            *db.S3Credential `json:"item"`
}

func (a *Auth) listS3Credentials(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromRequest(r)
	if !ok {
		jsonResponse(http.StatusUnauthorized, Error{Code: http.StatusUnauthorized, Err: "请先登录 Fily"}, w)
		return
	}
	creds, err := a.accounts.ListS3Credentials(principal.AccountID)
	if err != nil {
		authError(w, err)
		return
	}
	JSONResponse(creds, w)
}

func (a *Auth) createS3Credential(w http.ResponseWriter, r *http.Request) {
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
	item, secret, err := a.accounts.CreateS3Credential(principal.AccountID, input.Name, input.Permission, expiresAt)
	if err != nil {
		authError(w, err)
		return
	}
	jsonResponse(http.StatusCreated, createS3CredentialResponse{
		AccessKeyID:     item.AccessKeyID,
		SecretAccessKey: secret,
		Item:            item,
	}, w)
}

func (a *Auth) revokeS3Credential(w http.ResponseWriter, r *http.Request) {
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
	if err := a.accounts.RevokeS3Credential(principal.AccountID, id); err != nil {
		authError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
