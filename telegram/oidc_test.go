package telegram

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testOIDCClientID     = "8740969799"
	testOIDCClientSecret = "oidc-secret"
	testOIDCRedirectURI  = "https://xwallet-v.vercel.app/telegram/callback"
)

const testRenderHost = "xwallet-go-cd6c.onrender.com"

func TestOIDCRedirectURI(t *testing.T) {
	cases := []struct {
		name        string
		env         string
		requestHost string
		want        string
	}{
		{"empty", "", testRenderHost, defaultOIDCRedirectURI},
		{"canonical", testOIDCRedirectURI, testRenderHost, defaultOIDCRedirectURI},
		{"canonical quoted", `"https://xwallet-v.vercel.app/telegram/callback"`, testRenderHost, defaultOIDCRedirectURI},
		{"canonical trailing slash", "https://xwallet-v.vercel.app/telegram/callback/", testRenderHost, defaultOIDCRedirectURI},
		{"origin only", "https://xwallet-v.vercel.app", testRenderHost, defaultOIDCRedirectURI},
		{"other path", "https://xwallet-v.vercel.app/other", testRenderHost, defaultOIDCRedirectURI},
		{"query", "https://xwallet-v.vercel.app/telegram/callback?x=1", testRenderHost, defaultOIDCRedirectURI},
		{"no scheme", "xwallet-v.vercel.app/telegram/callback", testRenderHost, defaultOIDCRedirectURI},
		{"spaces", "   ", testRenderHost, defaultOIDCRedirectURI},
		{"backend host", "https://xwallet-go-cd6c.onrender.com/telegram/callback", testRenderHost, defaultOIDCRedirectURI},
		{"unregistered host", "https://example.com/telegram/callback", testRenderHost, defaultOIDCRedirectURI},
		{"http production", "http://xwallet-v.vercel.app/telegram/callback", testRenderHost, defaultOIDCRedirectURI},
		{"localhost env on production", "http://localhost:5173/telegram/callback", testRenderHost, defaultOIDCRedirectURI},
		{"127 env on production", "http://127.0.0.1:5173/telegram/callback", testRenderHost, defaultOIDCRedirectURI},
		{"localhost env on LAN host", "http://localhost:5173/telegram/callback", "192.168.1.10:8080", defaultOIDCRedirectURI},
		{"localhost local dev", "http://localhost:5173/telegram/callback", "localhost:8080", "http://localhost:5173/telegram/callback"},
		{"127 local dev", "http://127.0.0.1:5173/telegram/callback", "127.0.0.1:8080", "http://127.0.0.1:5173/telegram/callback"},
		{"ipv6 local dev", "http://localhost:5173/telegram/callback", "[::1]:8080", "http://localhost:5173/telegram/callback"},
		{"canonical local dev", testOIDCRedirectURI, "localhost:8080", defaultOIDCRedirectURI},
		{"bad env local dev", "http://example.com/callback", "localhost:8080", defaultOIDCRedirectURI},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TELEGRAM_OIDC_REDIRECT_URI", tc.env)
			if got := oidcRedirectURI(tc.requestHost); got != tc.want {
				t.Fatalf("oidcRedirectURI(%q) = %q, want %q", tc.requestHost, got, tc.want)
			}
		})
	}
}

func TestOIDCStartURLContainsRegisteredRedirect(t *testing.T) {
	t.Setenv("TELEGRAM_OIDC_CLIENT_ID", testOIDCClientID)
	t.Setenv("TELEGRAM_OIDC_CLIENT_SECRET", testOIDCClientSecret)
	t.Setenv("TELEGRAM_OIDC_REDIRECT_URI", "http://localhost:5173/telegram/callback")
	t.Setenv("TELEGRAM_OIDC_ISSUER", "")

	cfg, err := oidcConfigFromEnv(testRenderHost)
	if err != nil {
		t.Fatalf("oidcConfigFromEnv error: %v", err)
	}
	q := url.Values{}
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", oidcScopes)
	q.Set("state", "state")
	q.Set("code_challenge", pkceChallenge("verifier"))
	q.Set("code_challenge_method", "S256")
	authURL, err := url.Parse(cfg.Issuer + "/auth?" + q.Encode())
	if err != nil {
		t.Fatalf("parse auth url: %v", err)
	}
	if got := authURL.Query().Get("redirect_uri"); got != defaultOIDCRedirectURI {
		t.Fatalf("redirect_uri = %q, want %q", got, defaultOIDCRedirectURI)
	}
}

func TestOIDCConfigHandler(t *testing.T) {
	t.Setenv("TELEGRAM_OIDC_CLIENT_ID", testOIDCClientID)
	t.Setenv("TELEGRAM_OIDC_CLIENT_SECRET", testOIDCClientSecret)
	t.Setenv("TELEGRAM_OIDC_REDIRECT_URI", "http://localhost:5173/telegram/callback")
	t.Setenv("TELEGRAM_OIDC_ISSUER", "")

	req := httptest.NewRequest(http.MethodGet, "https://"+testRenderHost+"/telegram/oidc/config", nil)
	req.Host = testRenderHost
	rec := httptest.NewRecorder()
	OIDCConfigHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Configured     bool   `json:"configured"`
		ClientID       string `json:"clientId"`
		RedirectURI    string `json:"redirectUri"`
		EnvRedirectURI string `json:"envRedirectUri"`
		LocalRequest   bool   `json:"localRequest"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	if !body.Configured || body.ClientID != testOIDCClientID || body.RedirectURI != defaultOIDCRedirectURI || body.LocalRequest {
		t.Fatalf("unexpected config response: %+v", body)
	}
	if body.EnvRedirectURI != "http://localhost:5173/telegram/callback" {
		t.Fatalf("envRedirectUri = %q", body.EnvRedirectURI)
	}
	if strings.Contains(rec.Body.String(), testOIDCClientSecret) {
		t.Fatal("config response leaked the client secret")
	}
}

func TestPKCEChallengeRFCVector(t *testing.T) {
	// RFC 7636, Appendix B.
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := pkceChallenge(verifier); got != want {
		t.Fatalf("pkceChallenge() = %q, want %q", got, want)
	}
}

func TestRandomURLToken(t *testing.T) {
	a, err := randomURLToken(32)
	if err != nil {
		t.Fatalf("randomURLToken error: %v", err)
	}
	b, err := randomURLToken(32)
	if err != nil {
		t.Fatalf("randomURLToken error: %v", err)
	}
	if a == b || len(a) < 40 {
		t.Fatalf("unexpected tokens %q and %q", a, b)
	}
	if _, err := base64.RawURLEncoding.DecodeString(a); err != nil {
		t.Fatalf("token is not base64url: %v", err)
	}
}

func validOIDCClaims(issuer string) jwt.MapClaims {
	now := time.Now()
	return jwt.MapClaims{
		"iss":                   issuer,
		"aud":                   testOIDCClientID,
		"sub":                   "1234123412341234123",
		"iat":                   now.Unix(),
		"exp":                   now.Add(time.Hour).Unix(),
		"id":                    8464355162,
		"name":                  "X Lavelia",
		"preferred_username":    "xlavelia",
		"phone_number":          "79991234567",
		"phone_number_verified": true,
	}
}

// newOIDCTestServer starts a mock Telegram OIDC provider (JWKS + token endpoint).
func newOIDCTestServer(t *testing.T, signKey *rsa.PrivateKey, issueClaims func(issuer string) jwt.MapClaims) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var ts *httptest.Server

	mux.HandleFunc("/.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		pub := &signKey.PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"alg": "RS256",
				"kid": "k1",
				"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			}},
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id, secret, ok := r.BasicAuth()
		_ = r.ParseForm()
		if !ok || id != testOIDCClientID || secret != testOIDCClientSecret {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client"})
			return
		}
		if r.PostForm.Get("grant_type") != "authorization_code" ||
			r.PostForm.Get("code") != "good-code" ||
			r.PostForm.Get("code_verifier") != "good-verifier" ||
			r.PostForm.Get("redirect_uri") != testOIDCRedirectURI ||
			r.PostForm.Get("client_id") != testOIDCClientID {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, issueClaims(ts.URL))
		tok.Header["kid"] = "k1"
		signed, err := tok.SignedString(signKey)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     signed,
		})
	})

	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func testOIDCClient(ts *httptest.Server) *oidcClient {
	return &oidcClient{
		cfg: OIDCConfig{
			Issuer:       ts.URL,
			ClientID:     testOIDCClientID,
			ClientSecret: testOIDCClientSecret,
			RedirectURI:  testOIDCRedirectURI,
		},
		http: ts.Client(),
	}
}

func signTestToken(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "k1"
	signed, err := tok.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func TestOIDCExchangeAndVerifyIDToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	ts := newOIDCTestServer(t, key, validOIDCClaims)
	client := testOIDCClient(ts)

	idToken, err := client.exchangeCode(context.Background(), "good-code", "good-verifier", testOIDCRedirectURI)
	if err != nil {
		t.Fatalf("exchangeCode error: %v", err)
	}
	claims, err := client.verifyIDToken(context.Background(), idToken)
	if err != nil {
		t.Fatalf("verifyIDToken error: %v", err)
	}
	if got := claims.telegramID(); got != 8464355162 {
		t.Fatalf("telegramID = %d, want 8464355162", got)
	}
	if claims.PreferredUsername != "xlavelia" || claims.PhoneNumber != "79991234567" || !claims.PhoneVerified {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	first, last := claims.nameParts()
	if first != "X" || last != "Lavelia" {
		t.Fatalf("nameParts = %q %q, want X Lavelia", first, last)
	}
}

func TestOIDCExchangeRejectsBadCodeVerifier(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	ts := newOIDCTestServer(t, key, validOIDCClaims)
	client := testOIDCClient(ts)

	if _, err := client.exchangeCode(context.Background(), "good-code", "WRONG-verifier", testOIDCRedirectURI); err == nil {
		t.Fatal("exchangeCode accepted a wrong PKCE verifier")
	}
	if _, err := client.exchangeCode(context.Background(), "bad-code", "good-verifier", testOIDCRedirectURI); err == nil {
		t.Fatal("exchangeCode accepted a wrong authorization code")
	}
}

func TestOIDCVerifyIDTokenRejectsBadTokens(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	ts := newOIDCTestServer(t, key, validOIDCClaims)
	client := testOIDCClient(ts)

	cases := []struct {
		name   string
		mutate func(jwt.MapClaims)
	}{
		{"wrong audience", func(c jwt.MapClaims) { c["aud"] = "999999" }},
		{"wrong issuer", func(c jwt.MapClaims) { c["iss"] = "https://evil.example" }},
		{"expired", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }},
		{"no exp", func(c jwt.MapClaims) { delete(c, "exp") }},
		{"no user id", func(c jwt.MapClaims) { delete(c, "id"); delete(c, "sub") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := validOIDCClaims(ts.URL)
			tc.mutate(claims)
			raw := signTestToken(t, key, claims)
			if _, err := client.verifyIDToken(context.Background(), raw); err == nil {
				t.Fatalf("verifyIDToken accepted token with %s", tc.name)
			}
		})
	}

	t.Run("signed by another key", func(t *testing.T) {
		raw := signTestToken(t, otherKey, validOIDCClaims(ts.URL))
		if _, err := client.verifyIDToken(context.Background(), raw); err == nil {
			t.Fatal("verifyIDToken accepted a token signed by another key")
		}
	})

	t.Run("tampered token", func(t *testing.T) {
		claims := validOIDCClaims(ts.URL)
		raw := signTestToken(t, key, claims)
		claims["id"] = 111111111
		tampered := signTestToken(t, key, claims)
		// Reuse the valid signature with the modified payload.
		parts := splitToken(raw)
		tamperedParts := splitToken(tampered)
		if _, err := client.verifyIDToken(context.Background(), tamperedParts[0]+"."+parts[1]+"."+tamperedParts[2]); err == nil {
			t.Fatal("verifyIDToken accepted a token with a swapped payload")
		}
	})
}

func splitToken(raw string) [3]string {
	var parts [3]string
	start := 0
	idx := 0
	for i := 0; i < len(raw) && idx < 2; i++ {
		if raw[i] == '.' {
			parts[idx] = raw[start:i]
			idx++
			start = i + 1
		}
	}
	parts[2] = raw[start:]
	return parts
}
