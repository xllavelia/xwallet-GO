package admin_http

import (
	"encoding/json"
	"net/http"

	"xwallet-server/user_vouchers_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

type grantVoucherGiftRequest struct {
	PlayerID string `json:"playerId"`
	Tier     string `json:"tier"`
}

func GrantVoucherGiftHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req grantVoucherGiftRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.PlayerID == "" {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		tier := req.Tier
		if tier != user_vouchers_sql.TierLight && tier != user_vouchers_sql.TierMedium && tier != user_vouchers_sql.TierHeavy {
			tier = user_vouchers_sql.TierLight
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, req.PlayerID)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		g, err := user_vouchers_sql.GrantGift(r.Context(), pool, userID, tier, "admin", "")
		if err != nil {
			http.Error(w, "could not grant voucher gift", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(g)
	}
}
