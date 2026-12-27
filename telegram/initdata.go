package telegram

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// InitUser is the Telegram user object embedded in WebApp.initData.
type InitUser struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Username     string `json:"username"`
	LanguageCode string `json:"language_code"`
	PhotoURL     string `json:"photo_url"`
}

// InitData is the verified payload of Telegram.WebApp.initData.
type InitData struct {
	User     InitUser
	AuthDate time.Time
	QueryID  string
	ChatType string
	Raw      map[string]string
}

var (
	ErrInitDataInvalid = errors.New("telegram initData is invalid")
	ErrInitDataExpired = errors.New("telegram initData is expired")
)

// telegramWebAppPublicKeyHex is Telegram's production Ed25519 public key used
// to verify the "signature" field of Mini App initData without the bot token.
// https://core.telegram.org/bots/webapps#validating-data-for-third-party-use
const telegramWebAppPublicKeyHex = "e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d"

var telegramWebAppPublicKey = func() ed25519.PublicKey {
	key, _ := hex.DecodeString(telegramWebAppPublicKeyHex)
	return ed25519.PublicKey(key)
}()

// ValidateInitData checks the integrity of Telegram.WebApp.initData and returns
// the signed user. maxAge <= 0 disables the freshness check.
//
// Modern Telegram clients include a "signature" field signed by Telegram with
// the bot ID. When the bot token is missing or stale, that signature is checked
// instead (or as well) using Telegram's public key, so a rotated bot token on one
// server does not break verification. The older hash-based check with the bot
// token is kept for clients that do not send "signature" yet.
func ValidateInitData(raw, botToken string, maxAge time.Duration) (*InitData, error) {
	botID := ""
	if token := strings.TrimSpace(botToken); token != "" {
		if i := strings.IndexByte(token, ':'); i > 0 {
			botID = token[:i]
		}
	}
	return validateInitData(raw, botToken, botID, maxAge)
}

func validateInitData(raw, botToken, botID string, maxAge time.Duration) (*InitData, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrInitDataInvalid
	}

	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, ErrInitDataInvalid
	}

	receivedHash := strings.ToLower(strings.TrimSpace(values.Get("hash")))
	receivedSignature := strings.TrimSpace(values.Get("signature"))

	fields := make(map[string]string, len(values))
	keys := make([]string, 0, len(values))
	for key, vals := range values {
		if key == "hash" || key == "signature" {
			continue
		}
		if len(vals) != 1 {
			return nil, ErrInitDataInvalid
		}
		fields[key] = vals[0]
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var check strings.Builder
	for i, key := range keys {
		if i > 0 {
			check.WriteByte('\n')
		}
		check.WriteString(key)
		check.WriteByte('=')
		check.WriteString(fields[key])
	}
	checkString := check.String()

	verified := false

	// 1) Legacy check: hash = HMAC_SHA256(data_check_string, secret_key),
	// where secret_key = HMAC_SHA256(bot_token, "WebAppData").
	if strings.TrimSpace(botToken) != "" && receivedHash != "" {
		secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
		secretMAC.Write([]byte(botToken))
		secret := secretMAC.Sum(nil)

		dataMAC := hmac.New(sha256.New, secret)
		dataMAC.Write([]byte(checkString))
		expected := hex.EncodeToString(dataMAC.Sum(nil))
		if hmac.Equal([]byte(expected), []byte(receivedHash)) {
			verified = true
		}
	}

	// 2) Third-party check: Ed25519 signature over
	// "<bot_id>:WebAppData\n<data_check_string>".
	if !verified && botID != "" && receivedSignature != "" {
		sig, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(receivedSignature, "="))
		if err == nil && len(sig) == ed25519.SignatureSize {
			message := botID + ":WebAppData\n" + checkString
			if ed25519.Verify(telegramWebAppPublicKey, []byte(message), sig) {
				verified = true
			}
		}
	}

	if !verified {
		return nil, ErrInitDataInvalid
	}

	authUnix, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil || authUnix <= 0 {
		return nil, ErrInitDataInvalid
	}
	authDate := time.Unix(authUnix, 0)
	if maxAge > 0 {
		now := time.Now()
		if now.Sub(authDate) > maxAge {
			return nil, ErrInitDataExpired
		}
		if authDate.After(now.Add(5 * time.Minute)) {
			return nil, ErrInitDataInvalid
		}
	}

	var user InitUser
	if err := json.Unmarshal([]byte(fields["user"]), &user); err != nil || user.ID == 0 {
		return nil, ErrInitDataInvalid
	}

	return &InitData{
		User:     user,
		AuthDate: authDate,
		QueryID:  fields["query_id"],
		ChatType: fields["chat_type"],
		Raw:      fields,
	}, nil
}
