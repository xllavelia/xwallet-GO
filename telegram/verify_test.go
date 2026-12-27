package telegram

import "testing"

func TestGenerateVerificationCode(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		code, err := generateVerificationCode()
		if err != nil {
			t.Fatalf("generateVerificationCode returned error: %v", err)
		}
		if len(code) != verificationCodeLength || !allDigits(code) {
			t.Fatalf("unexpected code %q", code)
		}
		seen[code] = true
	}
	if len(seen) < 50 {
		t.Fatalf("codes are not random enough: %d unique out of 200", len(seen))
	}
}

func TestHashCodeDependsOnPlayerAndToken(t *testing.T) {
	base := hashCode("token-a", "123456", "654321")
	if base == hashCode("token-b", "123456", "654321") {
		t.Fatal("code hash must depend on the bot token")
	}
	if base == hashCode("token-a", "123457", "654321") {
		t.Fatal("code hash must depend on the player")
	}
	if base == hashCode("token-a", "123456", "654322") {
		t.Fatal("code hash must depend on the code")
	}
	if base != hashCode("token-a", "123456", "654321") {
		t.Fatal("code hash must be deterministic")
	}
}

func TestAllDigits(t *testing.T) {
	for _, s := range []string{"0", "123456", "000000"} {
		if !allDigits(s) {
			t.Fatalf("allDigits(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "12a456", " 123", "12 34", "-123"} {
		if allDigits(s) {
			t.Fatalf("allDigits(%q) = true, want false", s)
		}
	}
}
