package admin_http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xwallet-server/promo_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

var allowedPromoRewardTypes = map[string]bool{
	"usdt":                true,
	"voucher_gift_light":  true,
	"voucher_gift_medium": true,
	"voucher_gift_heavy":  true,
	"usdt_voucher":        true,
	"lavx_voucher":        true,
	"ref_xp_voucher":      true,
	"fee_voucher":         true,
}

func ListPromosHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		items, err := promo_sql.ListPromoCodes(r.Context(), pool)
		if err != nil {
			http.Error(w, "could not list promo codes", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

type createPromoRequest struct {
	Code               string  `json:"code"`
	RewardType         string  `json:"rewardType"`
	RewardValue        float64 `json:"rewardValue"`
	RewardDurationDays *int    `json:"rewardDurationDays"`
	MaxUses            *int    `json:"maxUses"`
	ExpiresAt          string  `json:"expiresAt"`
}

func CreatePromoHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req createPromoRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		code := strings.ToUpper(strings.TrimSpace(req.Code))
		if code == "" || len(code) > 20 {
			http.Error(w, "code must be 1-20 characters", http.StatusBadRequest)
			return
		}
		if !allowedPromoRewardTypes[req.RewardType] {
			http.Error(w, "unsupported reward type", http.StatusBadRequest)
			return
		}
		if req.RewardValue <= 0 {
			http.Error(w, "rewardValue must be positive", http.StatusBadRequest)
			return
		}
		if req.MaxUses != nil && *req.MaxUses <= 0 {
			req.MaxUses = nil
		}
		if req.RewardDurationDays != nil && *req.RewardDurationDays <= 0 {
			req.RewardDurationDays = nil
		}

		var expiresAt *time.Time
		if s := strings.TrimSpace(req.ExpiresAt); s != "" {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				expiresAt = &t
			} else if t, err := time.Parse("2006-01-02T15:04", s); err == nil {
				expiresAt = &t
			} else if t, err := time.Parse("2006-01-02", s); err == nil {
				expiresAt = &t
			}
		}

		p, err := promo_sql.CreatePromoCode(r.Context(), pool, promo_sql.CreatePromoParams{
			Code:               code,
			RewardType:         req.RewardType,
			RewardValue:        req.RewardValue,
			RewardDurationDays: req.RewardDurationDays,
			MaxUses:            req.MaxUses,
			ExpiresAt:          expiresAt,
		})
		if err != nil {
			if errors.Is(err, promo_sql.ErrDuplicateCode) {
				http.Error(w, "promo code already exists", http.StatusConflict)
				return
			}
			http.Error(w, "could not create promo code", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(p)
	}
}

func DeletePromoHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete && r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		idStr := r.URL.Query().Get("id")
		id, err := strconv.Atoi(idStr)
		if err != nil || id <= 0 {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if err := promo_sql.DeletePromoCode(r.Context(), pool, id); err != nil {
			if errors.Is(err, promo_sql.ErrPromoNotFound) {
				http.Error(w, "promo code not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not delete promo code", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"deleted": true, "id": id})
	}
}
