package telegram

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/auth_http"
)

// webAppInitDataMaxAge limits how old a Mini App launch may be before its
// initData stops being accepted. Reopening the Mini App from the bot refreshes it.
const webAppInitDataMaxAge = 24 * time.Hour

// webAppBotID returns the numeric bot ID used to bind the Ed25519 signature of
// Mini App initData. It comes from TELEGRAM_BOT_TOKEN, with
// TELEGRAM_OIDC_CLIENT_ID as a fallback when the token is absent.
func webAppBotID(botToken string) string {
	if token := strings.TrimSpace(botToken); token != "" {
		if i := strings.IndexByte(token, ':'); i > 0 {
			return token[:i]
		}
	}
	return strings.TrimSpace(os.Getenv("TELEGRAM_OIDC_CLIENT_ID"))
}

// webAppUserFromInitData verifies Telegram.WebApp.initData and converts the
// signed Telegram user into the profile used for linking.
func webAppUserFromInitData(raw, botToken string, maxAge time.Duration) (OIDCUser, error) {
	data, err := validateInitData(raw, botToken, webAppBotID(botToken), maxAge)
	if err != nil {
		return OIDCUser{}, err
	}
	u := data.User
	return OIDCUser{
		TelegramID: u.ID,
		Username:   strings.TrimSpace(u.Username),
		FirstName:  strings.TrimSpace(u.FirstName),
		LastName:   strings.TrimSpace(u.LastName),
	}, nil
}

// initDataDebugSummary returns a short, non-secret description of the initData
// payload for diagnostics when the Mini App initData fails validation.
func initDataDebugSummary(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "empty"
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "parse_error"
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	botToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	return fmt.Sprintf(
		"rawLen=%d; keys=%s; hasHash=%v; hasSignature=%v; authDate=%s; botId=%s; tokenFp=%s",
		len(raw),
		strings.Join(keys, ","),
		values.Has("hash"),
		values.Has("signature"),
		values.Get("auth_date"),
		webAppBotID(botToken),
		botTokenFingerprint(botToken),
	)
}

// WebAppVerifyHandler verifies xID for users who opened the app as a Telegram
// Mini App. OIDC cannot complete inside Telegram's own WebView (Telegram cannot
// open itself to confirm the login), so the Mini App uses the initData that
// Telegram signs with the bot token. The one-Telegram-ID-to-one-account rule is
// enforced by the same LinkAndVerifyWebApp transaction as the OIDC callback.
func WebAppVerifyHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
		if botToken == "" && webAppBotID(botToken) == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Telegram bot is not configured on the server yet"})
			return
		}

		var body struct {
			InitData string `json:"initData"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		if strings.TrimSpace(body.InitData) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Open Xavero from the Telegram bot and try again"})
			return
		}

		user, err := webAppUserFromInitData(body.InitData, botToken, webAppInitDataMaxAge)
		if errors.Is(err, ErrInitDataExpired) {
			log.Printf("telegram webapp verify: expired initData for player %s", authUser.PlayerID)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Telegram session expired. Close and reopen Xavero from the bot, then try again.", "reason": "initdata_expired"})
			return
		}
		if err != nil {
			summary := initDataDebugSummary(body.InitData)
			log.Printf("telegram webapp verify: initData rejected for player %s: %v (%s)", authUser.PlayerID, err, summary)
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":  "Telegram login could not be verified. Close and reopen Xavero from the bot. [" + summary + "]",
				"reason": "initdata_invalid",
				"debug":  summary,
			})
			return
		}

		err = LinkAndVerifyWebApp(r.Context(), pool, authUser.PlayerID, user)
		if errors.Is(err, ErrTelegramLinkedToAnother) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "This Telegram account is already linked to another Xavero account"})
			return
		}
		if errors.Is(err, ErrPlayerLinkedToAnother) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "This Xavero account is already linked to another Telegram account"})
			return
		}
		if err != nil {
			log.Printf("telegram webapp verify failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not verify Telegram login: " + err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"verified":   true,
			"telegramId": user.TelegramID,
			"username":   user.Username,
		})
	}
}
