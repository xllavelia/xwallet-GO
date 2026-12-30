package announcements_http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"xwallet-server/announcements_sql"
	"xwallet-server/auth_http"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func currentUserID(r *http.Request, pool *pgxpool.Pool) (int, bool) {
	authUser, ok := auth_http.UserFromContext(r)
	if !ok {
		return 0, false
	}
	id, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
	if err != nil {
		return 0, false
	}
	return id, true
}

func writeStoreError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, announcements_sql.ErrNotFound):
		writeError(w, http.StatusNotFound, announcements_sql.ErrNotFound.Error())
	case errors.Is(err, announcements_sql.ErrEmptyTitle),
		errors.Is(err, announcements_sql.ErrEmptyBody),
		errors.Is(err, announcements_sql.ErrTitleLong),
		errors.Is(err, announcements_sql.ErrBodyLong):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, fallback)
	}
}

// ActiveHandler — список новостей, которые текущий пользователь ещё не закрывал.
func ActiveHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		userID, ok := currentUserID(r, pool)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		items, err := announcements_sql.ListActiveForUser(r.Context(), pool, userID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load announcements")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// AllHandler — полный список объявлений для ленты новостей в Community.
// Не читает и не меняет announcement_dismissals, поэтому не влияет на статистику.
func AllHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		items, err := announcements_sql.ListAll(r.Context(), pool)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load announcements")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

type dismissRequest struct {
	ID int64 `json:"id"`
}

// DismissHandler — пользователь нажал крестик: новость больше не показывается именно ему.
func DismissHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		userID, ok := currentUserID(r, pool)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req dismissRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		if err := announcements_sql.Dismiss(r.Context(), pool, userID, req.ID); err != nil {
			writeStoreError(w, err, "could not dismiss announcement")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

type adminListResponse struct {
	Items      []announcements_sql.AdminAnnouncement `json:"items"`
	TotalUsers int                                   `json:"totalUsers"`
}

func AdminListHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		list, err := announcements_sql.ListForAdmin(r.Context(), pool)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load announcements")
			return
		}
		writeJSON(w, http.StatusOK, adminListResponse{Items: list.Items, TotalUsers: list.TotalUsers})
	}
}

type createRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func AdminCreateHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req createRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		created, err := announcements_sql.Create(r.Context(), pool, req.Title, req.Body)
		if err != nil {
			writeStoreError(w, err, "could not create announcement")
			return
		}
		writeJSON(w, http.StatusCreated, created)
	}
}

type idRequest struct {
	ID int64 `json:"id"`
}

func AdminResetHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req idRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		removed, err := announcements_sql.ResetDismissals(r.Context(), pool, req.ID)
		if err != nil {
			writeStoreError(w, err, "could not reset announcement")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reset": removed})
	}
}

func AdminDeleteHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id int64
		switch r.Method {
		case http.MethodDelete:
			parsed, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
			if err != nil || parsed <= 0 {
				writeError(w, http.StatusBadRequest, "invalid id")
				return
			}
			id = parsed
		case http.MethodPost:
			var req idRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
				writeError(w, http.StatusBadRequest, "invalid request")
				return
			}
			id = req.ID
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if err := announcements_sql.Delete(r.Context(), pool, id); err != nil {
			writeStoreError(w, err, "could not delete announcement")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}
