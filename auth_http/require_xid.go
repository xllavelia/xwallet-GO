package auth_http

import (
	"encoding/json"
	"net/http"

	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func RequireXId(pool *pgxpool.Pool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r)
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
			return
		}
		verified, err := users_sql.IsXIdVerifiedByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": "could not verify xID status"})
			return
		}
		if !verified {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": "xID verification required"})
			return
		}
		next(w, r)
	}
}
