package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const DefaultAPIBase = "https://api.telegram.org"

// APIError is a non-OK response from the Telegram Bot API.
type APIError struct {
	Method          string
	Code            int
	Description     string
	RetryAfter      int
	MigrateToChatID int64
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(" (retry after %ds)", e.RetryAfter)
	}
	return msg
}

// Blocked reports whether the user has blocked the bot / deleted the chat.
func (e *APIError) Blocked() bool {
	return e.Code == http.StatusForbidden
}

// Client is a minimal Telegram Bot API client.
type Client struct {
	Token   string
	HTTP    *http.Client
	APIBase string
}

func NewClient(token string) *Client {
	return &Client{
		Token:   strings.TrimSpace(token),
		HTTP:    &http.Client{Timeout: 20 * time.Second},
		APIBase: DefaultAPIBase,
	}
}

// Button is an inline URL button attached to a message.
type Button struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

type SendOptions struct {
	ParseMode             string
	DisableWebPagePreview bool
	Button                *Button
}

// SendMessage sends a text message to a private chat (chat_id = user's Telegram ID).
// The bot can only message users who have started the bot / opened its Mini App.
func (c *Client) SendMessage(ctx context.Context, chatID int64, text string, opts SendOptions) error {
	if c == nil || c.Token == "" {
		return errors.New("telegram bot token is not configured")
	}
	if chatID == 0 {
		return errors.New("telegram chat id is empty")
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("message text is empty")
	}

	payload := map[string]any{
		"chat_id": chatID,
		"text":    text,
	}
	if opts.ParseMode != "" {
		payload["parse_mode"] = opts.ParseMode
	}
	if opts.DisableWebPagePreview {
		payload["link_preview_options"] = map[string]any{"is_disabled": true}
	}
	if opts.Button != nil && opts.Button.Text != "" && opts.Button.URL != "" {
		payload["reply_markup"] = map[string]any{
			"inline_keyboard": [][]Button{{*opts.Button}},
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = DefaultAPIBase
	}
	endpoint := base + "/bot" + c.Token + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not build telegram request")
	}
	req.Header.Set("Content-Type", "application/json")

	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("telegram sendMessage: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var result struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		ErrorCode   int    `json:"error_code"`
		Parameters  *struct {
			RetryAfter      int   `json:"retry_after"`
			MigrateToChatID int64 `json:"migrate_to_chat_id"`
		} `json:"parameters"`
	}
	_ = json.Unmarshal(raw, &result)
	if resp.StatusCode == http.StatusOK && result.OK {
		return nil
	}

	apiErr := &APIError{
		Method:      "sendMessage",
		Code:        result.ErrorCode,
		Description: result.Description,
	}
	if apiErr.Code == 0 {
		apiErr.Code = resp.StatusCode
	}
	if apiErr.Description == "" {
		apiErr.Description = strings.TrimSpace(string(raw))
	}
	if result.Parameters != nil {
		apiErr.RetryAfter = result.Parameters.RetryAfter
		apiErr.MigrateToChatID = result.Parameters.MigrateToChatID
	}
	return apiErr
}
