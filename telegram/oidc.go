package telegram

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/auth_http"
)

// Telegram Login via OpenID Connect (Authorization Code + PKCE).
// Docs: https://core.telegram.org/widgets/login (OpenID Connect section).
//
// Required environment:
//
//	TELEGRAM_OIDC_CLIENT_SECRET  - Client Secret from BotFather -> Login Widget
//	TELEGRAM_OIDC_CLIENT_ID      - Client ID from BotFather (defaults to the bot ID from TELEGRAM_BOT_TOKEN)
//	TELEGRAM_OIDC_REDIRECT_URI   - registered callback URL (defaults to https://xwallet-v.vercel.app/telegram/callback)
//	TELEGRAM_OIDC_ISSUER         - optional override for tests (defaults to https://oauth.telegram.org)

const (
	defaultOIDCIssuer      = "https://oauth.telegram.org"
	defaultOIDCRedirectURI = "https://xwallet-v.vercel.app/telegram/callback"
	oidcStateTTL           = 10 * time.Minute
	oidcScopes             = "openid profile phone"
	oidcJWKSCacheTTL       = time.Hour
	oidcHTTPTimeout        = 15 * time.Second
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// OIDCConfig is the runtime configuration of the Telegram OIDC client.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURI  string
}

func oidcConfigFromEnv(requestHost string) (OIDCConfig, error) {
	issuer := strings.TrimRight(strings.TrimSpace(os.Getenv("TELEGRAM_OIDC_ISSUER")), "/")
	if issuer == "" {
		issuer = defaultOIDCIssuer
	}
	clientID := strings.TrimSpace(os.Getenv("TELEGRAM_OIDC_CLIENT_ID"))
	if clientID == "" {
		// The Client ID issued by BotFather is the numeric bot ID.
		if token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")); token != "" {
			if i := strings.IndexByte(token, ':'); i > 0 {
				clientID = token[:i]
			}
		}
	}
	secret := strings.TrimSpace(os.Getenv("TELEGRAM_OIDC_CLIENT_SECRET"))
	redirectURI := oidcRedirectURI(requestHost)
	if clientID == "" || secret == "" {
		return OIDCConfig{}, errors.New("telegram login is not configured")
	}
	return OIDCConfig{
		Issuer:       issuer,
		ClientID:     clientID,
		ClientSecret: secret,
		RedirectURI:  redirectURI,
	}, nil
}

// oidcRedirectURI returns the callback URL registered in BotFather.
//
// Telegram answers "redirect_uri required" for any redirect_uri whose host is
// not in the bot's Allowed URLs. The production backend is never served from
// localhost, so for every non-local request the canonical production callback
// is used unconditionally, regardless of TELEGRAM_OIDC_REDIRECT_URI. A local
// override is honoured only when the backend itself is called on localhost,
// which keeps local development possible without risking production.
func oidcRedirectURI(requestHost string) string {
	raw := strings.Trim(strings.TrimSpace(os.Getenv("TELEGRAM_OIDC_REDIRECT_URI")), `"'`)
	if raw == "" {
		return defaultOIDCRedirectURI
	}
	if !isLocalRequestHost(requestHost) {
		if raw != defaultOIDCRedirectURI {
			log.Printf("telegram oidc: ignoring TELEGRAM_OIDC_REDIRECT_URI %q for non-local request; using %s", raw, defaultOIDCRedirectURI)
		}
		return defaultOIDCRedirectURI
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		log.Printf("telegram oidc: ignoring invalid TELEGRAM_OIDC_REDIRECT_URI; using %s", defaultOIDCRedirectURI)
		return defaultOIDCRedirectURI
	}
	host := strings.ToLower(u.Hostname())
	if host == "xwallet-v.vercel.app" {
		if strings.TrimRight(u.Path, "/") == "/telegram/callback" {
			return defaultOIDCRedirectURI
		}
		log.Printf("telegram oidc: TELEGRAM_OIDC_REDIRECT_URI path must be /telegram/callback; using %s", defaultOIDCRedirectURI)
		return defaultOIDCRedirectURI
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return raw
	}
	log.Printf("telegram oidc: ignoring TELEGRAM_OIDC_REDIRECT_URI %q: host is not registered in BotFather; using %s", raw, defaultOIDCRedirectURI)
	return defaultOIDCRedirectURI
}

func isLocalRequestHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// botTokenFingerprint returns a short non-reversible identifier of the bot
// token configured on this server. It lets deployment diagnostics check
// whether the server uses the same bot token as BotFather without exposing it.
func botTokenFingerprint(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("xavero-bot-token-fingerprint:" + token))
	return hex.EncodeToString(sum[:6])
}

// OIDCConfigHandler exposes the non-secret OIDC client settings so deployment
// and BotFather configuration can be checked without signing in.
func OIDCConfigHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		fingerprint := botTokenFingerprint(os.Getenv("TELEGRAM_BOT_TOKEN"))
		cfg, err := oidcConfigFromEnv(r.Host)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"configured":          false,
				"redirectUri":         defaultOIDCRedirectURI,
				"botTokenFingerprint": fingerprint,
			})
			return
		}
		envRedirect := strings.Trim(strings.TrimSpace(os.Getenv("TELEGRAM_OIDC_REDIRECT_URI")), `"'`)
		writeJSON(w, http.StatusOK, map[string]any{
			"configured":          true,
			"issuer":              cfg.Issuer,
			"clientId":            cfg.ClientID,
			"redirectUri":         cfg.RedirectURI,
			"envRedirectUri":      envRedirect,
			"localRequest":        isLocalRequestHost(r.Host),
			"botTokenFingerprint": fingerprint,
		})
	}
}

// flexInt64 accepts both JSON numbers and numeric strings.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*f = flexInt64(n)
	return nil
}

type oidcClaims struct {
	jwt.RegisteredClaims
	ID                flexInt64 `json:"id"`
	Name              string    `json:"name"`
	GivenName         string    `json:"given_name"`
	FamilyName        string    `json:"family_name"`
	PreferredUsername string    `json:"preferred_username"`
	Picture           string    `json:"picture"`
	PhoneNumber       string    `json:"phone_number"`
	PhoneVerified     bool      `json:"phone_number_verified"`
}

// telegramID returns the numeric Telegram user ID. The "profile" scope puts it
// in the "id" claim; "sub" is only a fallback for tokens without "id".
func (c *oidcClaims) telegramID() int64 {
	if c.ID > 0 {
		return int64(c.ID)
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(c.Subject), 10, 64); err == nil && n > 0 {
		return n
	}
	return 0
}

func (c *oidcClaims) nameParts() (string, string) {
	if c.GivenName != "" || c.FamilyName != "" {
		return c.GivenName, c.FamilyName
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return "", ""
	}
	parts := strings.SplitN(name, " ", 2)
	if len(parts) == 2 {
		return parts[0], strings.TrimSpace(parts[1])
	}
	return parts[0], ""
}

type oidcKeyCache struct {
	mu        sync.Mutex
	issuer    string
	fetchedAt time.Time
	keys      map[string]*rsa.PublicKey
}

var defaultOIDCKeys oidcKeyCache

type oidcClient struct {
	cfg  OIDCConfig
	http *http.Client
}

func newOIDCClient(cfg OIDCConfig) *oidcClient {
	return &oidcClient{cfg: cfg, http: &http.Client{Timeout: oidcHTTPTimeout}}
}

type jwksDocument struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		Alg string `json:"alg"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

func fetchOIDCKeys(ctx context.Context, httpClient *http.Client, issuer string) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/jwks.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("telegram jwks: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram jwks returned HTTP %d", resp.StatusCode)
	}
	var doc jwksDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("telegram jwks: %w", err)
	}

	keys := make(map[string]*rsa.PublicKey)
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		if k.Alg != "" && k.Alg != "RS256" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil || len(nBytes) == 0 {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil || len(eBytes) == 0 || len(eBytes) > 8 {
			continue
		}
		e := 0
		for _, b := range eBytes {
			e = e<<8 | int(b)
		}
		if e < 3 {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}
	}
	if len(keys) == 0 {
		return nil, errors.New("telegram jwks has no usable RSA keys")
	}
	return keys, nil
}

func (c *oidcClient) signingKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	defaultOIDCKeys.mu.Lock()
	defer defaultOIDCKeys.mu.Unlock()

	fresh := defaultOIDCKeys.issuer == c.cfg.Issuer && defaultOIDCKeys.keys != nil && time.Since(defaultOIDCKeys.fetchedAt) < oidcJWKSCacheTTL
	if fresh {
		if key, ok := defaultOIDCKeys.keys[kid]; ok {
			return key, nil
		}
	}

	keys, err := fetchOIDCKeys(ctx, c.http, c.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	defaultOIDCKeys.issuer = c.cfg.Issuer
	defaultOIDCKeys.fetchedAt = time.Now()
	defaultOIDCKeys.keys = keys

	if key, ok := keys[kid]; ok {
		return key, nil
	}
	return nil, fmt.Errorf("unknown telegram signing key %q", kid)
}

func (c *oidcClient) exchangeCode(ctx context.Context, code, verifier, redirectURI string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Issuer+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("telegram token endpoint: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		_ = json.Unmarshal(raw, &apiErr)
		desc := strings.TrimSpace(apiErr.Error + " " + apiErr.ErrorDescription)
		if desc == "" {
			desc = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("telegram token endpoint: %s", desc)
	}

	var tokens struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(raw, &tokens); err != nil {
		return "", fmt.Errorf("telegram token response: %w", err)
	}
	if strings.TrimSpace(tokens.IDToken) == "" {
		return "", errors.New("telegram token response has no id_token")
	}
	return tokens.IDToken, nil
}

func (c *oidcClient) verifyIDToken(ctx context.Context, raw string) (*oidcClaims, error) {
	claims := &oidcClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(c.cfg.Issuer),
		jwt.WithAudience(c.cfg.ClientID),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second),
	)
	token, err := parser.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return c.signingKey(ctx, kid)
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("telegram id_token is not valid")
	}
	if claims.telegramID() <= 0 {
		return nil, errors.New("telegram id_token has no user id")
	}
	return claims, nil
}

func randomURLToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// pkceChallenge returns the S256 code challenge for a PKCE code verifier.
func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// OIDCStartHandler creates a single-use login session (state + PKCE verifier)
// and returns the Telegram authorization URL the browser should open.
func OIDCStartHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
		cfg, err := oidcConfigFromEnv(r.Host)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Telegram login is not configured on the server yet"})
			return
		}

		state, err := randomURLToken(32)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start Telegram login"})
			return
		}
		verifier, err := randomURLToken(48)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start Telegram login"})
			return
		}
		challenge := pkceChallenge(verifier)
		expiresAt := time.Now().Add(oidcStateTTL)

		if _, err := pool.Exec(r.Context(), `
			INSERT INTO telegram_oidc_states (state, player_id, code_verifier, redirect_uri, expires_at)
			VALUES ($1, $2, $3, $4, $5)
		`, state, authUser.PlayerID, verifier, cfg.RedirectURI, expiresAt); err != nil {
			log.Printf("telegram oidc state store failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start Telegram login"})
			return
		}
		_, _ = pool.Exec(r.Context(), `DELETE FROM telegram_oidc_states WHERE expires_at < NOW()`)

		q := url.Values{}
		q.Set("client_id", cfg.ClientID)
		q.Set("redirect_uri", cfg.RedirectURI)
		q.Set("response_type", "code")
		q.Set("scope", oidcScopes)
		q.Set("state", state)
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")

		writeJSON(w, http.StatusOK, map[string]any{
			"authUrl":   cfg.Issuer + "/auth?" + q.Encode(),
			"state":     state,
			"expiresIn": int(oidcStateTTL.Seconds()),
		})
	}
}

// OIDCCallbackHandler exchanges the authorization code for an id_token,
// validates it, enforces one Telegram ID -> one Xavero account, and issues xID.
func OIDCCallbackHandler(pool *pgxpool.Pool) http.HandlerFunc {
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
		cfg, err := oidcConfigFromEnv(r.Host)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Telegram login is not configured on the server yet"})
			return
		}

		var body struct {
			Code  string `json:"code"`
			State string `json:"state"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		code := strings.TrimSpace(body.Code)
		state := strings.TrimSpace(body.State)
		if code == "" || state == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Telegram did not return an authorization code"})
			return
		}

		// Consume the state atomically so it cannot be replayed.
		var (
			playerID    string
			verifier    string
			redirectURI string
			expiresAt   time.Time
		)
		err = pool.QueryRow(r.Context(), `
			DELETE FROM telegram_oidc_states WHERE state = $1
			RETURNING player_id, code_verifier, redirect_uri, expires_at
		`, state).Scan(&playerID, &verifier, &redirectURI, &expiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Telegram login session is invalid or already used. Press Verify with Telegram again."})
			return
		}
		if err != nil {
			log.Printf("telegram oidc state lookup failed: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify Telegram login"})
			return
		}
		if playerID != authUser.PlayerID {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Telegram login session belongs to another account"})
			return
		}
		if time.Now().After(expiresAt) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Telegram login session expired. Press Verify with Telegram again."})
			return
		}

		client := newOIDCClient(cfg)
		idToken, err := client.exchangeCode(r.Context(), code, verifier, redirectURI)
		if err != nil {
			log.Printf("telegram oidc token exchange failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not confirm login with Telegram. Please try again."})
			return
		}
		claims, err := client.verifyIDToken(r.Context(), idToken)
		if err != nil {
			log.Printf("telegram oidc id_token rejected for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Telegram login could not be verified"})
			return
		}

		firstName, lastName := claims.nameParts()
		user := OIDCUser{
			TelegramID: claims.telegramID(),
			Username:   strings.TrimSpace(claims.PreferredUsername),
			FirstName:  firstName,
			LastName:   lastName,
			Phone:      strings.TrimSpace(claims.PhoneNumber),
		}

		err = LinkAndVerify(r.Context(), pool, authUser.PlayerID, user)
		if errors.Is(err, ErrTelegramLinkedToAnother) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "This Telegram account is already linked to another Xavero account"})
			return
		}
		if errors.Is(err, ErrPlayerLinkedToAnother) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "This Xavero account is already linked to another Telegram account"})
			return
		}
		if err != nil {
			log.Printf("telegram oidc link failed for player %s: %v", authUser.PlayerID, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not link Telegram account"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"verified":   true,
			"telegramId": user.TelegramID,
			"username":   user.Username,
		})
	}
}
