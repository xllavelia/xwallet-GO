package user_vouchers_http

import (
	"encoding/json"
	"net/http"

	"xwallet-server/auth_http"
	"xwallet-server/prime_sql"
	"xwallet-server/user_vouchers_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

type devGrantRequest struct {
	Type   string  `json:"type"`
	Amount float64 `json:"amount"`
	Tier   string  `json:"tier"`
}

func DevGrantHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		authUser, ok := auth_http.UserFromContext(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req devGrantRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}

		// Allow granting sealed gifts directly for testing Light / Medium / Heavy drops.
		if req.Type == "gift_light" || req.Type == "gift_medium" || req.Type == "gift_heavy" {
			tier := user_vouchers_sql.TierLight
			if req.Type == "gift_medium" {
				tier = user_vouchers_sql.TierMedium
			} else if req.Type == "gift_heavy" {
				tier = user_vouchers_sql.TierHeavy
			}
			g, err := user_vouchers_sql.GrantGift(r.Context(), pool, userID, tier, "admin", "")
			if err != nil {
				http.Error(w, "could not grant gift", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(g)
			return
		}

		maxSlots, err := prime_sql.GetMaxVoucherSlots(r.Context(), pool, userID)
		if err != nil {
			maxSlots = prime_sql.DefaultVoucherSlots
		}

		var grantErr error
		if req.Type == "fee_discount" {
			grantErr = user_vouchers_sql.GrantFeeDiscountVoucher(r.Context(), pool, userID, req.Amount, 345600, "dev", maxSlots)
		} else if req.Type == "usdt_credit" || req.Type == "lavx_credit" || req.Type == "ref_xp_credit" {
			grantErr = user_vouchers_sql.GrantCreditVoucher(r.Context(), pool, userID, req.Type, req.Amount, "dev", maxSlots)
		} else {
			http.Error(w, "invalid voucher type", http.StatusBadRequest)
			return
		}

		if grantErr != nil {
			if grantErr == user_vouchers_sql.ErrSlotsFull {
				http.Error(w, "voucher slots are full", http.StatusConflict)
				return
			}
			http.Error(w, "could not grant voucher", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

func DevResetHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authUser, ok := auth_http.UserFromContext(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		if err := user_vouchers_sql.DeleteAllByUserID(r.Context(), pool, userID); err != nil {
			http.Error(w, "could not reset vouchers", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}
