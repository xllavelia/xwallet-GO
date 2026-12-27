package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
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

// ValidateInitData checks the HMAC-SHA256 signature of Telegram.WebApp.initData
// according to https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app
// and returns the signed user. maxAge <= 0 disables the freshness check.
func ValidateInitData(raw, botToken string, maxAge time.Duration) (*InitData, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.TrimSpace(botToken) == "" {
		return nil, ErrInitDataInvalid
	}

	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, ErrInitDataInvalid
	}

	receivedHash := strings.ToLower(strings.TrimSpace(values.Get("hash")))
	if receivedHash == "" {
		return nil, ErrInitDataInvalid
	}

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

	// secret_key = HMAC_SHA256(key: "WebAppData", data: bot_token)
	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(botToken))
	secret := secretMAC.Sum(nil)

	// hash = hex(HMAC_SHA256(key: secret_key, data: data_check_string))
	dataMAC := hmac.New(sha256.New, secret)
	dataMAC.Write([]byte(check.String()))
	expected := hex.EncodeToString(dataMAC.Sum(nil))

	if !hmac.Equal([]byte(expected), []byte(receivedHash)) {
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
