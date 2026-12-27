package admin_http

import (
	"encoding/json"
	"net/http"

	"xwallet-server/admin_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func GetEconomyHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rep, err := admin_sql.GetEconomyReport(r.Context(), pool)
		if err != nil {
			http.Error(w, "could not load economy report", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(rep)
	}
}
