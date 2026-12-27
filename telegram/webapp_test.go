package telegram

import (
	"errors"
	"strconv"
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
