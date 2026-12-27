package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/auth_http"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

const linkedConfirmationText = "Telegram linked to your Xavero account.\n\nVerification codes and important notifications will arrive here."

func sendLinkedConfirmation(botToken string, chatID int64) {
	client := NewClient(botToken)
	client.HTTP.Timeout = 8 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.SendMessage(ctx, chatID, linkedConfirmationText, SendOptions{
		Button: &Button{Text: "Open Xavero", URL: "https://xwallet-v.vercel.app/"},
	}); err != nil {
		log.Printf("telegram link confirmation for chat %d failed: %v", chatID, err)
	}
}

// LinkHandler links the authenticated xwallet player to the Telegram account
// that opened the Mini App. The initData signature is verified with the bot token.
func LinkHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}

		authUser, ok := auth_http.UserFromContext(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}

		botToken := os.Getenv("TELEGRAM_BOT_TOKEN")
		if botToken == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "telegram bot is not configured"})
			return
		}

		var body struct {
			InitData string `json:"initData"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}

		data, err := ValidateInitData(body.InitData, botToken, 24*time.Hour)
		if err != nil {
			if errors.Is(err, ErrInitDataExpired) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "telegram session expired"})
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid telegram initData"})
			return
		}
		if data.User.IsBot {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bots are not allowed"})
			return
		}

		created, err := LinkAccount(r.Context(), pool, authUser.PlayerID, data.User)
		if err != nil {
			log.Printf("telegram link failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not link telegram account"})
			return
		}

		// Первая привязка: сразу пишем пользователю в чат с ботом, чтобы он видел, что всё работает.
		if created {
			go sendLinkedConfirmation(botToken, data.User.ID)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"linked":     true,
			"telegramId": data.User.ID,
			"username":   data.User.Username,
		})
	}
}
