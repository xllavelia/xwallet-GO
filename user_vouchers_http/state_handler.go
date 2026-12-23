package user_vouchers_http

import (
	"encoding/json"
	"errors"
	"net/http"

	"xwallet-server/auth_http"
	"xwallet-server/prime_sql"
	"xwallet-server/user_vouchers_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

type vouchersStateResponse struct {
	Vouchers        []voucherResponse             `json:"vouchers"`
	Gifts           []user_vouchers_sql.VoucherGift `json:"gifts"`
	Stats           user_vouchers_sql.VoucherStats  `json:"stats"`
	LightGiftReady  bool                          `json:"lightGiftReady"`
	NextLightGiftAt string                        `json:"nextLightGiftAt,omitempty"`
	MaxSlots        int                           `json:"maxSlots"`
	UsedSlots       int                           `json:"usedSlots"`
}

func StateHandler(pool *pgxpool.Pool) http.HandlerFunc {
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

		vouchers, err := user_vouchers_sql.GetByUserID(r.Context(), pool, userID)
		if err != nil {
			http.Error(w, "could not load vouchers", http.StatusInternalServerError)
			return
		}
		gifts, err := user_vouchers_sql.GetGiftsByUserID(r.Context(), pool, userID)
		if err != nil {
			http.Error(w, "could not load gifts", http.StatusInternalServerError)
			return
		}
		stats, _ := user_vouchers_sql.GetVoucherStats(r.Context(), pool, userID)
		ready, nextAt, _ := user_vouchers_sql.LightGiftStatus(r.Context(), pool, userID)
		maxSlots, err := prime_sql.GetMaxVoucherSlots(r.Context(), pool, userID)
		if err != nil {
			maxSlots = prime_sql.DefaultVoucherSlots
		}

		items := make([]voucherResponse, 0, len(vouchers))
		for _, v := range vouchers {
			items = append(items, toResponse(v))
		}

		resp := vouchersStateResponse{
			Vouchers:       items,
			Gifts:          gifts,
			Stats:          stats,
			LightGiftReady: ready,
			MaxSlots:       maxSlots,
			UsedSlots:      len(items),
		}
		if nextAt != nil {
			resp.NextLightGiftAt = nextAt.Format("2006-01-02T15:04:05Z")
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

func ClaimFreeGiftHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}

		g, err := user_vouchers_sql.ClaimFreeLightGift(r.Context(), pool, userID)
		if err != nil {
			if errors.Is(err, user_vouchers_sql.ErrGiftNotReady) {
				http.Error(w, "next light gift is not ready yet", http.StatusTooEarly)
				return
			}
			http.Error(w, "could not claim gift", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(g)
	}
}

type openGiftRequest struct {
	ID int `json:"id"`
}

func OpenGiftHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
		var req openGiftRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		maxSlots, err := prime_sql.GetMaxVoucherSlots(r.Context(), pool, userID)
		if err != nil {
			maxSlots = prime_sql.DefaultVoucherSlots
		}

		g, v, err := user_vouchers_sql.OpenGift(r.Context(), pool, req.ID, userID, maxSlots)
		if err != nil {
			if errors.Is(err, user_vouchers_sql.ErrGiftNotFound) {
				http.Error(w, "gift not found or already opened", http.StatusNotFound)
				return
			}
			if errors.Is(err, user_vouchers_sql.ErrSlotsFull) {
				http.Error(w, "all voucher slots are full", http.StatusConflict)
				return
			}
			http.Error(w, "could not open gift", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"gift":    g,
			"voucher": toResponse(v),
		})
	}
}
