package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signInitData(t *testing.T, botToken string, fields map[string]string) string {
	t.Helper()
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if k == "signature" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+fields[k])
	}
	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(botToken))
	secret := secretMAC.Sum(nil)
	dataMAC := hmac.New(sha256.New, secret)
	dataMAC.Write([]byte(strings.Join(parts, "\n")))
	fields["hash"] = hex.EncodeToString(dataMAC.Sum(nil))

	q := url.Values{}
	for k, v := range fields {
		q.Set(k, v)
	}
	return q.Encode()
}

func TestValidateInitDataOK(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	now := time.Now().Unix()
	raw := signInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(now, 10),
		"query_id":  "AAHdF6IQAAAAAN0XohDhrOrc",
		"user":      `{"id":279058397,"first_name":"Vladislav","last_name":"Kibenko","username":"vdkfrost","language_code":"ru","is_premium":true}`,
	})

	data, err := ValidateInitData(raw, token, 24*time.Hour)
	if err != nil {
		t.Fatalf("ValidateInitData returned error: %v", err)
	}
	if data.User.ID != 279058397 || data.User.Username != "vdkfrost" {
		t.Fatalf("unexpected user: %+v", data.User)
	}
	if data.QueryID != "AAHdF6IQAAAAAN0XohDhrOrc" {
		t.Fatalf("unexpected query id: %q", data.QueryID)
	}
}

func TestValidateInitDataRejectsTampering(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	now := time.Now().Unix()
	raw := signInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(now, 10),
		"user":      `{"id":111,"first_name":"Real"}`,
	})

	tampered := strings.Replace(raw, "111", "222", 1)
	if _, err := ValidateInitData(tampered, token, 24*time.Hour); !errors.Is(err, ErrInitDataInvalid) {
		t.Fatalf("expected ErrInitDataInvalid for tampered data, got %v", err)
	}
	if _, err := ValidateInitData(raw, "999:OTHER-TOKEN", 24*time.Hour); !errors.Is(err, ErrInitDataInvalid) {
		t.Fatalf("expected ErrInitDataInvalid for wrong bot token, got %v", err)
	}
}

func TestValidateInitDataExpired(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	old := time.Now().Add(-48 * time.Hour).Unix()
	raw := signInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(old, 10),
		"user":      `{"id":111,"first_name":"Old"}`,
	})
	if _, err := ValidateInitData(raw, token, 24*time.Hour); !errors.Is(err, ErrInitDataExpired) {
		t.Fatalf("expected ErrInitDataExpired, got %v", err)
	}
	// Without a freshness limit old (but correctly signed) data is accepted.
	if _, err := ValidateInitData(raw, token, 0); err != nil {
		t.Fatalf("expected valid data with maxAge=0, got %v", err)
	}
}

func TestValidateInitDataIgnoresSignatureField(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	now := time.Now().Unix()
	raw := signInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(now, 10),
		"user":      `{"id":111,"first_name":"Signed"}`,
		"signature": "third-party-ed25519-signature",
	})
	if _, err := ValidateInitData(raw, token, 24*time.Hour); err != nil {
		t.Fatalf("expected signature field to be ignored, got %v", err)
	}
}

func TestValidateInitDataEmpty(t *testing.T) {
	if _, err := ValidateInitData("", "tok", time.Hour); !errors.Is(err, ErrInitDataInvalid) {
		t.Fatalf("expected ErrInitDataInvalid for empty data, got %v", err)
	}
}
