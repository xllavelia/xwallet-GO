package poker_http

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/auth_http"
	"xwallet-server/poker_sql"
	"xwallet-server/users_sql"
)

type userContext struct {
	ID       int
	Username string
}

func getUserContext(r *http.Request, pool *pgxpool.Pool) (userContext, bool) {
	authUser, ok := auth_http.UserFromContext(r)
	if !ok {
		return userContext{}, false
	}
	userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
	if err != nil {
		return userContext{}, false
	}
	return userContext{ID: userID, Username: authUser.PlayerID}, true
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, msg string, status int) {
	writeJSON(w, status, map[string]interface{}{"error": msg})
}

func CreateHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RoomType string  `json:"roomType"`
			BuyIn    float64 `json:"buyIn"`
			BotCount int     `json:"botCount"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.CreateRoom(r.Context(), pool, u.ID, u.Username, req.RoomType, req.BuyIn, req.BotCount)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}

func StateHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		roomIDStr := r.URL.Query().Get("roomId")
		roomID, _ := strconv.ParseInt(roomIDStr, 10, 64)
		if roomID == 0 {
			writeError(w, "roomId is required", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.GetRoomState(r.Context(), pool, roomID, u.ID)
		if err != nil {
			writeError(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}

func ActionHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RoomID int64   `json:"roomId"`
			Action string  `json:"action"`
			Amount float64 `json:"amount"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.Act(r.Context(), pool, u.ID, req.RoomID, req.Action, req.Amount)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}

func JoinHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Code   string `json:"code"`
			RoomID int64  `json:"roomId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.JoinRoom(r.Context(), pool, u.ID, u.Username, req.Code, req.RoomID)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}

func PublicRoomsHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rooms, err := poker_sql.ListPublicRooms(r.Context(), pool)
		if err != nil {
			writeError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, rooms)
	}
}

func NextHandHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RoomID int64 `json:"roomId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.NextHand(r.Context(), pool, req.RoomID, u.ID)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}

// LeaveHandler возвращает остаток фишек игрока на основной баланс и закрывает/обновляет комнату.
func LeaveHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RoomID int64 `json:"roomId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		refund, err := poker_sql.LeaveRoom(r.Context(), pool, u.ID, req.RoomID)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "refund": refund})
	}
}

// StepHandler продвигает локальный стол ровно на один видимый шаг (ход бота, улица или шоудаун).
func StepHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RoomID int64 `json:"roomId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.StepRoom(r.Context(), pool, u.ID, req.RoomID)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}

// UndoHandler откатывает последний фолд игрока в локальном лобби в течение 1 минуты.
func UndoHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, ok := getUserContext(r, pool)
		if !ok {
			writeError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RoomID int64 `json:"roomId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, "invalid request", http.StatusBadRequest)
			return
		}
		room, err := poker_sql.UndoFold(r.Context(), pool, u.ID, req.RoomID)
		if err != nil {
			writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, room)
	}
}
