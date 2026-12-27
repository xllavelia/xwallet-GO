package telegram

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWebAppUserFromInitDataOK(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	raw := signInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
		"query_id":  "AAHdF6IQAAAAAN0XohDhrOrc",
		"user":      `{"id":8464355162,"first_name":"X","last_name":"Lavelia","username":"xlavelia","language_code":"ru"}`,
	})

	user, err := webAppUserFromInitData(raw, token, time.Hour)
	if err != nil {
		t.Fatalf("webAppUserFromInitData error: %v", err)
	}
	if user.TelegramID != 8464355162 || user.Username != "xlavelia" || user.FirstName != "X" || user.LastName != "Lavelia" {
		t.Fatalf("unexpected user: %+v", user)
	}
}

func TestWebAppUserFromInitDataRejectsWrongToken(t *testing.T) {
	now := time.Now().Unix()
	raw := signInitData(t, "123456:TEST-TOKEN", map[string]string{
		"auth_date": strconv.FormatInt(now, 10),
		"user":      `{"id":8464355162,"first_name":"X"}`,
	})
	if _, err := webAppUserFromInitData(raw, "999:OTHER-TOKEN", time.Hour); !errors.Is(err, ErrInitDataInvalid) {
		t.Fatalf("expected ErrInitDataInvalid, got %v", err)
	}
}

func TestWebAppUserFromInitDataExpired(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	raw := signInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Add(-48*time.Hour).Unix(), 10),
		"user":      `{"id":8464355162,"first_name":"X"}`,
	})
	if _, err := webAppUserFromInitData(raw, token, webAppInitDataMaxAge); !errors.Is(err, ErrInitDataExpired) {
		t.Fatalf("expected ErrInitDataExpired, got %v", err)
	}
}

// signInitDataEd25519 mimics a modern Telegram client: it signs the fields with
// Telegram's private key (represented here by a test key pair) using the
// third-party data-check-string format that includes the bot ID.
func signInitDataEd25519(t *testing.T, priv ed25519.PrivateKey, botID string, fields map[string]string) string {
	t.Helper()
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+fields[k])
	}
	message := botID + ":WebAppData\n" + strings.Join(parts, "\n")
	sig := ed25519.Sign(priv, []byte(message))

	q := url.Values{}
	for k, v := range fields {
		q.Set(k, v)
	}
	q.Set("hash", strings.Repeat("0", 64))
	q.Set("signature", base64.RawURLEncoding.EncodeToString(sig))
	return q.Encode()
}

func withTestWebAppKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	old := telegramWebAppPublicKey
	telegramWebAppPublicKey = pub
	t.Cleanup(func() { telegramWebAppPublicKey = old })
	return priv
}

func TestWebAppUserFromInitDataSignedWithStaleToken(t *testing.T) {
	priv := withTestWebAppKey(t)
	const botID = "8740969799"
	raw := signInitDataEd25519(t, priv, botID, map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
		"query_id":  "AAHdF6IQAAAAAN0XohDhrOrc",
		"user":      `{"id":8464355162,"first_name":"X","username":"xlavelia"}`,
	})

	// The bot token has the right bot ID but the wrong secret (e.g. Render still
	// has the token that was revoked in BotFather). The Ed25519 signature must
	// still verify the launch.
	user, err := webAppUserFromInitData(raw, botID+":STALE-TOKEN", time.Hour)
	if err != nil {
		t.Fatalf("signature verification failed with stale bot token: %v", err)
	}
	if user.TelegramID != 8464355162 || user.Username != "xlavelia" {
		t.Fatalf("unexpected user: %+v", user)
	}

	// Even with no bot token at all the signature is enough when the bot ID is
	// known from the OIDC configuration.
	t.Setenv("TELEGRAM_OIDC_CLIENT_ID", botID)
	user, err = webAppUserFromInitData(raw, "", time.Hour)
	if err != nil {
		t.Fatalf("signature verification without bot token failed: %v", err)
	}
	if user.TelegramID != 8464355162 {
		t.Fatalf("unexpected user without token: %+v", user)
	}
}

func TestWebAppUserFromInitDataSignatureBoundToBot(t *testing.T) {
	priv := withTestWebAppKey(t)
	raw := signInitDataEd25519(t, priv, "8740969799", map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
		"user":      `{"id":8464355162,"first_name":"X"}`,
	})
	// initData issued for another bot must not verify our bot.
	if _, err := webAppUserFromInitData(raw, "999:OTHER-TOKEN", time.Hour); !errors.Is(err, ErrInitDataInvalid) {
		t.Fatalf("expected ErrInitDataInvalid for another bot, got %v", err)
	}
}

func TestWebAppUserFromInitDataSignatureTampered(t *testing.T) {
	priv := withTestWebAppKey(t)
	raw := signInitDataEd25519(t, priv, "8740969799", map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
		"user":      `{"id":8464355162,"first_name":"X"}`,
	})
	tampered := strings.Replace(raw, "8464355162", "1111111111", 1)
	if _, err := webAppUserFromInitData(tampered, "8740969799:STALE-TOKEN", time.Hour); !errors.Is(err, ErrInitDataInvalid) {
		t.Fatalf("expected ErrInitDataInvalid for tampered initData, got %v", err)
	}
}

func TestWebAppUserFromInitDataSignatureExpired(t *testing.T) {
	priv := withTestWebAppKey(t)
	raw := signInitDataEd25519(t, priv, "8740969799", map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Add(-48*time.Hour).Unix(), 10),
		"user":      `{"id":8464355162,"first_name":"X"}`,
	})
	if _, err := webAppUserFromInitData(raw, "8740969799:STALE-TOKEN", webAppInitDataMaxAge); !errors.Is(err, ErrInitDataExpired) {
		t.Fatalf("expected ErrInitDataExpired, got %v", err)
	}
}
