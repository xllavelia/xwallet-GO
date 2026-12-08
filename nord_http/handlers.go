package nord_http

import (
	"encoding/json"
	"errors"
	"net/http"

	"xwallet-server/auth_http"
	"xwallet-server/nord_sql"
	"xwallet-server/users_sql"
	"xwallet-server/wallet_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func getUserID(r *http.Request, pool *pgxpool.Pool) (int, bool) {
	authUser, ok := auth_http.UserFromContext(r)
	if !ok {
		return 0, false
	}
	userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
	if err != nil {
		return 0, false
	}
	return userID, true
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func mapActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, wallet_sql.ErrInsufficientBalanceTx):
		writeJSONError(w, http.StatusBadRequest, "недостаточно средств")
	case errors.Is(err, nord_sql.ErrUnknownComponent), errors.Is(err, nord_sql.ErrNotOwned),
		errors.Is(err, nord_sql.ErrSlotOccupied), errors.Is(err, nord_sql.ErrSlotEmpty),
		errors.Is(err, nord_sql.ErrIncompatible), errors.Is(err, nord_sql.ErrBoardRequired),
		errors.Is(err, nord_sql.ErrPortOccupied), errors.Is(err, nord_sql.ErrInvalidWire),
		errors.Is(err, nord_sql.ErrNoCable), errors.Is(err, nord_sql.ErrInsufficientNord),
		errors.Is(err, nord_sql.ErrMinExchange):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, nord_sql.ErrPortNotFound):
		writeJSONError(w, http.StatusNotFound, "порт не найден")
	default:
		writeJSONError(w, http.StatusInternalServerError, "внутренняя ошибка")
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeJSONError(w, http.StatusBadRequest, "неверные данные")
		return false
	}
	return true
}

// GET /nord/state
func StateHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		state, err := nord_sql.GetState(r.Context(), pool, userID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(state)
	}
}

// POST /nord/shop/buy  { componentId, qty }
func BuyHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			ComponentID string `json:"componentId"`
			Qty         int    `json:"qty"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := nord_sql.BuyComponent(r.Context(), pool, userID, body.ComponentID, body.Qty); err != nil {
			mapActionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /nord/shop/sell  { componentId, qty }
func SellHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			ComponentID string `json:"componentId"`
			Qty         int    `json:"qty"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := nord_sql.SellComponent(r.Context(), pool, userID, body.ComponentID, body.Qty); err != nil {
			mapActionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /nord/build/install  { slotId, componentId }
func InstallHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			SlotID      string `json:"slotId"`
			ComponentID string `json:"componentId"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := nord_sql.InstallComponent(r.Context(), pool, userID, body.SlotID, body.ComponentID); err != nil {
			mapActionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /nord/build/remove  { slotId }
func RemoveHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			SlotID string `json:"slotId"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := nord_sql.RemoveComponent(r.Context(), pool, userID, body.SlotID); err != nil {
			mapActionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /nord/wire/connect  { from, to }
func ConnectHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := nord_sql.ConnectWire(r.Context(), pool, userID, body.From, body.To); err != nil {
			mapActionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /nord/wire/disconnect  { from, to }
func DisconnectHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := nord_sql.DisconnectWire(r.Context(), pool, userID, body.From, body.To); err != nil {
			mapActionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// POST /nord/exchange  { amount } в†’ { usd }
func ExchangeHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "метод не разрешён")
			return
		}
		userID, ok := getUserID(r, pool)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		var body struct {
			Amount float64 `json:"amount"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		usd, err := nord_sql.ExchangeNord(r.Context(), pool, userID, body.Amount)
		if err != nil {
			mapActionError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]float64{"usd": usd})
	}
}

