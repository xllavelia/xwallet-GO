package checks_http

import (
	"encoding/json"
	"errors"
	"net/http"

	"xwallet-server/auth_http"
	"xwallet-server/checks_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func CreateHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			TotalAmount    float64 `json:"totalAmount"`
			MaxClaims      int     `json:"maxClaims"`
			TargetPlayerID string  `json:"targetPlayerId"`
			RequireXId     bool    `json:"requireXId"`
			Message        string  `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		c, err := checks_sql.CreateCheck(r.Context(), pool, checks_sql.CreateParams{
			CreatorID:      userID,
			TotalAmount:    req.TotalAmount,
			MaxClaims:      req.MaxClaims,
			TargetPlayerID: req.TargetPlayerID,
			RequireXId:     req.RequireXId,
			Message:        req.Message,
		})
		if err != nil {
			switch {
			case errors.Is(err, checks_sql.ErrInvalidCheckParams):
				writeErr(w, http.StatusBadRequest, err.Error())
			case errors.Is(err, checks_sql.ErrInsufficientFunds):
				writeErr(w, http.StatusPaymentRequired, err.Error())
			default:
				writeErr(w, http.StatusInternalServerError, "could not create check")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(c)
	}
}

func MyHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		items, err := checks_sql.ListMyChecks(r.Context(), pool, userID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not load checks")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

func DetailHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			writeErr(w, http.StatusBadRequest, "code is required")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		c, err := checks_sql.GetCheckDetail(r.Context(), pool, code, userID)
		if err != nil {
			if errors.Is(err, checks_sql.ErrCheckNotFound) {
				writeErr(w, http.StatusNotFound, err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, "could not load check")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c)
	}
}

func ClaimHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
			writeErr(w, http.StatusBadRequest, "code is required")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		verified, _ := users_sql.IsXIdVerifiedByPlayerID(r.Context(), pool, user.PlayerID)
		amount, c, err := checks_sql.ClaimCheck(r.Context(), pool, req.Code, userID, user.PlayerID, verified)
		if err != nil {
			switch {
			case errors.Is(err, checks_sql.ErrCheckNotFound):
				writeErr(w, http.StatusNotFound, err.Error())
			case errors.Is(err, checks_sql.ErrCheckInactive):
				writeErr(w, http.StatusGone, err.Error())
			case errors.Is(err, checks_sql.ErrAlreadyClaimed), errors.Is(err, checks_sql.ErrCannotClaimOwn):
				writeErr(w, http.StatusConflict, err.Error())
			case errors.Is(err, checks_sql.ErrTargetMismatch), errors.Is(err, checks_sql.ErrXIdRequired):
				writeErr(w, http.StatusForbidden, err.Error())
			default:
				writeErr(w, http.StatusInternalServerError, "could not claim check")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"amount": amount, "check": c})
	}
}

func CancelHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
			writeErr(w, http.StatusBadRequest, "code is required")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		refunded, err := checks_sql.CancelCheck(r.Context(), pool, req.Code, userID)
		if err != nil {
			switch {
			case errors.Is(err, checks_sql.ErrCheckNotFound):
				writeErr(w, http.StatusNotFound, err.Error())
			case errors.Is(err, checks_sql.ErrNotCheckOwner):
				writeErr(w, http.StatusForbidden, err.Error())
			case errors.Is(err, checks_sql.ErrCheckInactive):
				writeErr(w, http.StatusGone, err.Error())
			default:
				writeErr(w, http.StatusInternalServerError, "could not cancel check")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"refunded": refunded, "cancelled": true})
	}
}
