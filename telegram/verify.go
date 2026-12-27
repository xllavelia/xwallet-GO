package telegram

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/auth_http"
	"xwallet-server/users_sql"
)

const (
	verificationCodeTTL     = 10 * time.Minute
	verificationResendDelay = 60 * time.Second
	verificationMaxAttempts = 5
	verificationCodeLength  = 6
)

func generateVerificationCode() (string, error) {
	var b strings.Builder
	ten := big.NewInt(10)
	for i := 0; i < verificationCodeLength; i++ {
		n, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", err
		}
		b.WriteByte(byte('0' + n.Int64()))
	}
	return b.String(), nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// hashCode stores only an HMAC of the code, so a database leak does not reveal
// active verification codes.
func hashCode(botToken, playerID, code string) string {
	mac := hmac.New(sha256.New, []byte(botToken))
	mac.Write([]byte("xavero-xid-code:" + playerID + ":" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

func sendVerifiedMessage(botToken string, chatID int64, playerID string) {
	client := NewClient(botToken)
	client.HTTP.Timeout = 8 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	text := "xID verified\n\nYour Xavero account @" + playerID + " is now verified. P2P trading and NFT market actions are unlocked."
	if err := client.SendMessage(ctx, chatID, text, SendOptions{}); err != nil {
		log.Printf("telegram xID confirmation for chat %d failed: %v", chatID, err)
	}
}

// VerifyStatusHandler reports whether the current player has a linked Telegram
// account and where the verification code will be sent.
func VerifyStatusHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		authUser, ok := auth_http.UserFromContext(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}

		link, err := GetLinkByPlayerID(r.Context(), pool, authUser.PlayerID)
		if errors.Is(err, ErrNotLinked) {
			writeJSON(w, http.StatusOK, map[string]any{
				"linked":        false,
				"botConfigured": strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")) != "",
			})
			return
		}
		if err != nil {
			log.Printf("telegram link lookup failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check Telegram link"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"linked":        true,
			"username":      link.Username,
			"firstName":     link.FirstName,
			"botConfigured": strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")) != "",
		})
	}
}

// SendCodeHandler generates a one-time code and sends it to the player's
// Telegram chat with the bot (no admin involvement, no SMS cost).
func SendCodeHandler(pool *pgxpool.Pool) http.HandlerFunc {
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

		botToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
		if botToken == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "telegram bot is not configured"})
			return
		}

		link, err := GetLinkByPlayerID(r.Context(), pool, authUser.PlayerID)
		if errors.Is(err, ErrNotLinked) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Telegram is not linked yet. Open Xavero from the Telegram bot and sign in there once."})
			return
		}
		if err != nil {
			log.Printf("telegram link lookup failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check Telegram link"})
			return
		}

		var lastSent time.Time
		err = pool.QueryRow(r.Context(), `
			SELECT sent_at FROM telegram_verification_codes WHERE player_id = $1
		`, authUser.PlayerID).Scan(&lastSent)
		if err == nil {
			elapsed := time.Since(lastSent)
			if elapsed < verificationResendDelay {
				wait := int((verificationResendDelay - elapsed).Seconds()) + 1
				w.Header().Set("Retry-After", strconv.Itoa(wait))
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error":      fmt.Sprintf("Please wait %d seconds before requesting a new code", wait),
					"retryAfter": wait,
				})
				return
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			log.Printf("telegram code cooldown lookup failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create verification code"})
			return
		}

		code, err := generateVerificationCode()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create verification code"})
			return
		}

		expiresAt := time.Now().Add(verificationCodeTTL)
		_, err = pool.Exec(r.Context(), `
			INSERT INTO telegram_verification_codes (player_id, telegram_id, code_hash, expires_at, attempts, sent_at)
			VALUES ($1, $2, $3, $4, 0, NOW())
			ON CONFLICT (player_id) DO UPDATE SET
				telegram_id = EXCLUDED.telegram_id,
				code_hash   = EXCLUDED.code_hash,
				expires_at  = EXCLUDED.expires_at,
				attempts    = 0,
				sent_at     = NOW()
		`, authUser.PlayerID, link.TelegramID, hashCode(botToken, authUser.PlayerID, code), expiresAt)
		if err != nil {
			log.Printf("telegram code store failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create verification code"})
			return
		}

		text := fmt.Sprintf(
			"Your Xavero verification code:\n\n%s\n\nIt expires in %d minutes. Never share this code with anyone.",
			code, int(verificationCodeTTL.Minutes()),
		)
		client := NewClient(botToken)
		sendCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := client.SendMessage(sendCtx, link.TelegramID, text, SendOptions{}); err != nil {
			_, _ = pool.Exec(context.Background(), `DELETE FROM telegram_verification_codes WHERE player_id = $1`, authUser.PlayerID)
			log.Printf("telegram verification code for player %s failed: %v", authUser.PlayerID, err)
			var apiErr *APIError
			if errors.As(err, &apiErr) && apiErr.Blocked() {
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The bot is blocked in Telegram. Unblock it, press Start in the bot chat and try again."})
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not send the code to Telegram. Please try again."})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"sent":        true,
			"username":    link.Username,
			"firstName":   link.FirstName,
			"expiresIn":   int(verificationCodeTTL.Seconds()),
			"resendAfter": int(verificationResendDelay.Seconds()),
		})
	}
}

// ConfirmCodeHandler checks the code from Telegram and issues xID automatically.
func ConfirmCodeHandler(pool *pgxpool.Pool) http.HandlerFunc {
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

		botToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
		if botToken == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "telegram bot is not configured"})
			return
		}

		var body struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		code := strings.Join(strings.Fields(body.Code), "")
		if len(code) != verificationCodeLength || !allDigits(code) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Enter the %d-digit code from Telegram", verificationCodeLength)})
			return
		}

		var (
			telegramID int64
			codeHash   string
			expiresAt  time.Time
			attempts   int
		)
		err := pool.QueryRow(r.Context(), `
			SELECT telegram_id, code_hash, expires_at, attempts
			FROM telegram_verification_codes
			WHERE player_id = $1
		`, authUser.PlayerID).Scan(&telegramID, &codeHash, &expiresAt, &attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Request a verification code first"})
			return
		}
		if err != nil {
			log.Printf("telegram code lookup failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check verification code"})
			return
		}

		if attempts >= verificationMaxAttempts {
			_, _ = pool.Exec(r.Context(), `DELETE FROM telegram_verification_codes WHERE player_id = $1`, authUser.PlayerID)
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many attempts. Request a new code."})
			return
		}
		if time.Now().After(expiresAt) {
			_, _ = pool.Exec(r.Context(), `DELETE FROM telegram_verification_codes WHERE player_id = $1`, authUser.PlayerID)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The code has expired. Request a new one."})
			return
		}

		expected := hashCode(botToken, authUser.PlayerID, code)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(codeHash)) != 1 {
			attempts++
			_, _ = pool.Exec(r.Context(), `UPDATE telegram_verification_codes SET attempts = $2 WHERE player_id = $1`, authUser.PlayerID, attempts)
			left := verificationMaxAttempts - attempts
			if left <= 0 {
				_, _ = pool.Exec(r.Context(), `DELETE FROM telegram_verification_codes WHERE player_id = $1`, authUser.PlayerID)
				writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many attempts. Request a new code."})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":        fmt.Sprintf("Invalid code. %d attempt(s) left.", left),
				"attemptsLeft": left,
			})
			return
		}

		if err := users_sql.MarkXIdVerifiedByTelegram(r.Context(), pool, authUser.PlayerID); err != nil {
			log.Printf("telegram xID verification failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify xID"})
			return
		}
		_, _ = pool.Exec(r.Context(), `DELETE FROM telegram_verification_codes WHERE player_id = $1`, authUser.PlayerID)

		go sendVerifiedMessage(botToken, telegramID, authUser.PlayerID)

		writeJSON(w, http.StatusOK, map[string]any{"verified": true})
	}
}
