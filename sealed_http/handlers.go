package sealed_http

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"xwallet-server/auth_http"
	"xwallet-server/sealed_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func InventoryHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		uid, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		inv, err := sealed_sql.GetInventory(r.Context(), pool, uid)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not load inventory")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(inv)
	}
}

func SendHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
			ToPlayerID string                  `json:"toPlayerId"`
			Theme      string                  `json:"theme"`
			Signature  string                  `json:"signature"`
			Rewards    []sealed_sql.RewardItem `json:"rewards"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		senderID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "sender not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, req.ToPlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "recipient not found")
			return
		}
		if senderID == peer.ID {
			writeErr(w, http.StatusBadRequest, "cannot send envelope to yourself")
			return
		}
		env, err := sealed_sql.CreateUserEnvelope(r.Context(), pool, senderID, peer.ID, req.Theme, req.Signature, req.Rewards)
		if err != nil {
			switch {
			case errors.Is(err, sealed_sql.ErrMinRewards), errors.Is(err, sealed_sql.ErrInvalidReward):
				writeErr(w, http.StatusBadRequest, err.Error())
			case errors.Is(err, sealed_sql.ErrInsufficientAsset):
				writeErr(w, http.StatusPaymentRequired, err.Error())
			default:
				writeErr(w, http.StatusInternalServerError, "could not create sealed envelope")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(env)
	}
}

func PendingHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		uid, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		items, err := sealed_sql.ListPending(r.Context(), pool, uid)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not load sealed envelopes")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

func OpenHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
		uid, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		env, err := sealed_sql.OpenEnvelope(r.Context(), pool, req.Code, uid)
		if err != nil {
			switch {
			case errors.Is(err, sealed_sql.ErrEnvelopeNotFound):
				writeErr(w, http.StatusNotFound, err.Error())
			case errors.Is(err, sealed_sql.ErrAlreadyOpened):
				writeErr(w, http.StatusConflict, err.Error())
			case errors.Is(err, sealed_sql.ErrNotRecipient):
				writeErr(w, http.StatusForbidden, err.Error())
			default:
				log.Printf("sealed open failed (code=%s user=%d): %v", req.Code, uid, err)
				writeErr(w, http.StatusInternalServerError, "could not open envelope")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(env)
	}
}

func HistoryHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		uid, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		items, err := sealed_sql.ListUserHistory(r.Context(), pool, uid)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not load history")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

func AdminCreateHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
			TargetScope string                  `json:"targetScope"`
			ToPlayerID  string                  `json:"toPlayerId"`
			Theme       string                  `json:"theme"`
			Signature   string                  `json:"signature"`
			Rewards     []sealed_sql.RewardItem `json:"rewards"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		adminID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "admin not found")
			return
		}
		var recID *int
		if req.TargetScope == "user" {
			peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, req.ToPlayerID)
			if err != nil {
				writeErr(w, http.StatusNotFound, "recipient not found")
				return
			}
			recID = &peer.ID
		}
		env, err := sealed_sql.CreateAdminEnvelope(r.Context(), pool, adminID, req.TargetScope, recID, req.Theme, req.Signature, req.Rewards)
		if err != nil {
			if errors.Is(err, sealed_sql.ErrMinRewards) {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, "could not create admin drop")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(env)
	}
}

func AdminListHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := sealed_sql.ListAllAdmin(r.Context(), pool)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not list drops")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

func AdminDeleteHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Query().Get("id"))
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid id")
			return
		}
		if err := sealed_sql.DeleteAdminEnvelope(r.Context(), pool, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "could not delete")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"deleted": true, "id": id})
	}
}
