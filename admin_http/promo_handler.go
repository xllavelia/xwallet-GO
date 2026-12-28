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
	RequireXId         bool    `json:"requireXId"`
	RequirePrime       bool    `json:"requirePrime"`
	OnlyNewUsers       bool    `json:"onlyNewUsers"`
	MinTrades          int     `json:"minTrades"`
	BatchCount         int     `json:"batchCount"`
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
		if req.MinTrades < 0 {
			req.MinTrades = 0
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

		params := promo_sql.CreatePromoParams{
			Code:               strings.ToUpper(strings.TrimSpace(req.Code)),
			RewardType:         req.RewardType,
			RewardValue:        req.RewardValue,
			RewardDurationDays: req.RewardDurationDays,
			MaxUses:            req.MaxUses,
			ExpiresAt:          expiresAt,
			RequireXId:         req.RequireXId,
			RequirePrime:       req.RequirePrime,
			OnlyNewUsers:       req.OnlyNewUsers,
			MinTrades:          req.MinTrades,
		}

		if req.BatchCount > 1 {
			if params.MaxUses == nil {
				one := 1
				params.MaxUses = &one
			}
			items, err := promo_sql.CreatePromoBatch(r.Context(), pool, params, req.BatchCount)
			if err != nil {
				http.Error(w, "could not create promo batch", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{"items": items, "count": len(items)})
			return
		}

		if params.Code == "" || len(params.Code) > 20 {
			http.Error(w, "code must be 1-20 characters", http.StatusBadRequest)
			return
		}

		p, err := promo_sql.CreatePromoCode(r.Context(), pool, params)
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

type togglePromoRequest struct {
	ID       int  `json:"id"`
	IsActive bool `json:"isActive"`
}

func TogglePromoHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req togglePromoRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		p, err := promo_sql.TogglePromoActive(r.Context(), pool, req.ID, req.IsActive)
		if err != nil {
			if errors.Is(err, promo_sql.ErrPromoNotFound) {
				http.Error(w, "promo code not found", http.StatusNotFound)
				return
			}
			http.Error(w, "could not update promo code", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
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
