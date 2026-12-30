package chat_sql

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUserNotFound = errors.New("user not found")
	ErrBlocked      = errors.New("cannot send message to this user")
	ErrInvalidEmoji = errors.New("unsupported reaction")
	ErrEmptyMessage = errors.New("message cannot be empty")
	ErrMsgNotFound  = errors.New("message not found")
)

var AllowedEmojis = map[string]bool{
	"🔥":  true,
	"❤️": true,
	"🏆":  true,
}

type UserPrefs struct {
	ArchiveNonFriends    bool `json:"archiveNonFriends"`
	NotificationsEnabled bool `json:"notificationsEnabled"`
}

type PeerSettings struct {
	Archived bool `json:"archived"`
	Muted    bool `json:"muted"`
	Blocked  bool `json:"blocked"`
}

type ChatThread struct {
	PeerPlayerID  string    `json:"peerPlayerId"`
	PeerUsername  string    `json:"peerUsername"`
	PeerAvatar    string    `json:"peerAvatar"`
	IsFriend      bool      `json:"isFriend"`
	LastMessage   string    `json:"lastMessage"`
	LastKind      string    `json:"lastKind"`
	LastAmount    float64   `json:"lastAmount"`
	LastSenderID  string    `json:"lastSenderId"`
	LastAt        time.Time `json:"lastAt"`
	UnreadCount   int       `json:"unreadCount"`
	Archived      bool      `json:"archived"`
	Muted         bool      `json:"muted"`
	Blocked       bool      `json:"blocked"`
	BlockedByPeer bool      `json:"blockedByPeer"`
	Online        bool      `json:"online"`
}

type ChatMessage struct {
	ID             int64               `json:"id"`
	SenderPlayerID string              `json:"senderPlayerId"`
	RecipientID    string              `json:"recipientPlayerId"`
	Kind           string              `json:"kind"`
	Body           string              `json:"body"`
	TransferID     *int                `json:"transferId"`
	TransferAmount float64             `json:"transferAmount"`
	TransferRef    string              `json:"transferRef"`
	ReplyToID      *int64              `json:"replyToId"`
	ReplyPreview   string              `json:"replyPreview"`
	CheckCode      string              `json:"checkCode"`
	ReqStatus      string              `json:"reqStatus"`
	Reactions      map[string][]string `json:"reactions"`
	ReadAt         *time.Time          `json:"readAt"`
	CreatedAt      time.Time           `json:"createdAt"`
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS chat_messages(
			id BIGSERIAL PRIMARY KEY,
			sender_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			recipient_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kind VARCHAR(16) NOT NULL DEFAULT 'text',
			body TEXT NOT NULL DEFAULT '',
			transfer_id INT,
			transfer_amount NUMERIC(14, 2) NOT NULL DEFAULT 0,
			transfer_ref VARCHAR(32) NOT NULL DEFAULT '',
			reactions_json JSONB NOT NULL DEFAULT '{}'::jsonb,
			read_at TIMESTAMP,
			created_at TIMESTAMP NOT NULL DEFAULT now()
		);
		CREATE INDEX IF NOT EXISTS idx_chat_messages_pair ON chat_messages(sender_id, recipient_id, id DESC);
		CREATE INDEX IF NOT EXISTS idx_chat_messages_recipient_unread ON chat_messages(recipient_id) WHERE read_at IS NULL;

		CREATE TABLE IF NOT EXISTS chat_settings(
			user_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			peer_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			archived BOOLEAN NOT NULL DEFAULT false,
			muted BOOLEAN NOT NULL DEFAULT false,
			blocked BOOLEAN NOT NULL DEFAULT false,
			PRIMARY KEY(user_id, peer_id)
		);

		CREATE TABLE IF NOT EXISTS chat_user_prefs(
			user_id INT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			archive_non_friends BOOLEAN NOT NULL DEFAULT false,
			notifications_enabled BOOLEAN NOT NULL DEFAULT true
		);

		ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS reply_to_id BIGINT;
		ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS reply_preview VARCHAR(120) NOT NULL DEFAULT '';
		ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS check_code VARCHAR(20) NOT NULL DEFAULT '';
		ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS req_status VARCHAR(16) NOT NULL DEFAULT '';
	`)
	return err
}

func GetPrefs(ctx context.Context, pool *pgxpool.Pool, userID int) (UserPrefs, error) {
	p := UserPrefs{ArchiveNonFriends: false, NotificationsEnabled: true}
	err := pool.QueryRow(ctx, `
		SELECT archive_non_friends, notifications_enabled FROM chat_user_prefs WHERE user_id = $1;
	`, userID).Scan(&p.ArchiveNonFriends, &p.NotificationsEnabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	return p, err
}

func SetPrefs(ctx context.Context, pool *pgxpool.Pool, userID int, archiveNonFriends, notificationsEnabled *bool) (UserPrefs, error) {
	cur, err := GetPrefs(ctx, pool, userID)
	if err != nil {
		return cur, err
	}
	if archiveNonFriends != nil {
		cur.ArchiveNonFriends = *archiveNonFriends
	}
	if notificationsEnabled != nil {
		cur.NotificationsEnabled = *notificationsEnabled
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO chat_user_prefs (user_id, archive_non_friends, notifications_enabled)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET
			archive_non_friends = EXCLUDED.archive_non_friends,
			notifications_enabled = EXCLUDED.notifications_enabled;
	`, userID, cur.ArchiveNonFriends, cur.NotificationsEnabled)
	return cur, err
}

func GetPeerSettings(ctx context.Context, pool *pgxpool.Pool, userID, peerID int) (PeerSettings, error) {
	var s PeerSettings
	err := pool.QueryRow(ctx, `
		SELECT archived, muted, blocked FROM chat_settings WHERE user_id = $1 AND peer_id = $2;
	`, userID, peerID).Scan(&s.Archived, &s.Muted, &s.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, err
}

func SetPeerSettings(ctx context.Context, pool *pgxpool.Pool, userID, peerID int, archived, muted, blocked *bool) (PeerSettings, error) {
	cur, err := GetPeerSettings(ctx, pool, userID, peerID)
	if err != nil {
		return cur, err
	}
	if archived != nil {
		cur.Archived = *archived
	}
	if muted != nil {
		cur.Muted = *muted
	}
	if blocked != nil {
		cur.Blocked = *blocked
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO chat_settings (user_id, peer_id, archived, muted, blocked)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, peer_id) DO UPDATE SET
			archived = EXCLUDED.archived,
			muted = EXCLUDED.muted,
			blocked = EXCLUDED.blocked;
	`, userID, peerID, cur.Archived, cur.Muted, cur.Blocked)
	return cur, err
}

func IsBlockedEitherWay(ctx context.Context, pool *pgxpool.Pool, userA, userB int) (bool, error) {
	var blocked bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM chat_settings
			WHERE blocked = true AND ((user_id = $1 AND peer_id = $2) OR (user_id = $2 AND peer_id = $1))
		);
	`, userA, userB).Scan(&blocked)
	return blocked, err
}

func isFriend(ctx context.Context, pool *pgxpool.Pool, userA, userB int) bool {
	low, high := userA, userB
	if low > high {
		low, high = high, low
	}
	var ok bool
	_ = pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM community_friendships
			WHERE user_low = $1 AND user_high = $2 AND state = 'accepted'
		);
	`, low, high).Scan(&ok)
	return ok
}

func encodeAvatar(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
}

func GetUserAvatar(ctx context.Context, pool *pgxpool.Pool, userID int) string {
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT avatar_thumb FROM user_profiles WHERE user_id = $1;`, userID).Scan(&raw); err != nil {
		return ""
	}
	return encodeAvatar(raw)
}

func ListThreads(ctx context.Context, pool *pgxpool.Pool, userID int) ([]ChatThread, error) {
	rows, err := pool.Query(ctx, `
		WITH peers AS (
			SELECT DISTINCT CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END AS peer_id
			FROM chat_messages
			WHERE sender_id = $1 OR recipient_id = $1
		),
		last_msg AS (
			SELECT DISTINCT ON (CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END)
				CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END AS peer_id,
				body, kind, transfer_amount::float8, sender_id, created_at
			FROM chat_messages
			WHERE sender_id = $1 OR recipient_id = $1
			ORDER BY CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END, id DESC
		)
		SELECT
			u.player_id,
			u.username,
			up.avatar_thumb,
			COALESCE(lm.body, ''),
			COALESCE(lm.kind, 'text'),
			COALESCE(lm.transfer_amount, 0),
			COALESCE(su.player_id, ''),
			lm.created_at,
			COALESCE((SELECT COUNT(*) FROM chat_messages m WHERE m.sender_id = p.peer_id AND m.recipient_id = $1 AND m.read_at IS NULL), 0),
			COALESCE(cs.archived, false),
			COALESCE(cs.muted, false),
			COALESCE(cs.blocked, false),
			COALESCE(ps.blocked, false),
			EXISTS(
				SELECT 1 FROM community_friendships cf
				WHERE cf.user_low = LEAST($1, p.peer_id) AND cf.user_high = GREATEST($1, p.peer_id) AND cf.state = 'accepted'
			)
		FROM peers p
		JOIN users u ON u.id = p.peer_id
		LEFT JOIN user_profiles up ON up.user_id = p.peer_id
		LEFT JOIN last_msg lm ON lm.peer_id = p.peer_id
		LEFT JOIN users su ON su.id = lm.sender_id
		LEFT JOIN chat_settings cs ON cs.user_id = $1 AND cs.peer_id = p.peer_id
		LEFT JOIN chat_settings ps ON ps.user_id = p.peer_id AND ps.peer_id = $1
		ORDER BY lm.created_at DESC NULLS LAST;
	`, userID)
	if err != nil {
		return listThreadsNoAvatar(ctx, pool, userID)
	}
	defer rows.Close()

	out := []ChatThread{}
	for rows.Next() {
		var t ChatThread
		var avatarRaw []byte
		if err := rows.Scan(
			&t.PeerPlayerID, &t.PeerUsername, &avatarRaw,
			&t.LastMessage, &t.LastKind, &t.LastAmount, &t.LastSenderID, &t.LastAt,
			&t.UnreadCount, &t.Archived, &t.Muted, &t.Blocked, &t.BlockedByPeer, &t.IsFriend,
		); err != nil {
			return listThreadsNoAvatar(ctx, pool, userID)
		}
		t.PeerAvatar = encodeAvatar(avatarRaw)
		out = append(out, t)
	}
	return out, rows.Err()
}

func listThreadsNoAvatar(ctx context.Context, pool *pgxpool.Pool, userID int) ([]ChatThread, error) {
	rows, err := pool.Query(ctx, `
		WITH peers AS (
			SELECT DISTINCT CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END AS peer_id
			FROM chat_messages
			WHERE sender_id = $1 OR recipient_id = $1
		),
		last_msg AS (
			SELECT DISTINCT ON (CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END)
				CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END AS peer_id,
				body, kind, transfer_amount::float8, sender_id, created_at
			FROM chat_messages
			WHERE sender_id = $1 OR recipient_id = $1
			ORDER BY CASE WHEN sender_id = $1 THEN recipient_id ELSE sender_id END, id DESC
		)
		SELECT
			u.player_id,
			u.username,
			COALESCE(lm.body, ''),
			COALESCE(lm.kind, 'text'),
			COALESCE(lm.transfer_amount, 0),
			COALESCE(su.player_id, ''),
			lm.created_at,
			COALESCE((SELECT COUNT(*) FROM chat_messages m WHERE m.sender_id = p.peer_id AND m.recipient_id = $1 AND m.read_at IS NULL), 0),
			COALESCE(cs.archived, false),
			COALESCE(cs.muted, false),
			COALESCE(cs.blocked, false),
			COALESCE(ps.blocked, false),
			EXISTS(
				SELECT 1 FROM community_friendships cf
				WHERE cf.user_low = LEAST($1, p.peer_id) AND cf.user_high = GREATEST($1, p.peer_id) AND cf.state = 'accepted'
			)
		FROM peers p
		JOIN users u ON u.id = p.peer_id
		LEFT JOIN last_msg lm ON lm.peer_id = p.peer_id
		LEFT JOIN users su ON su.id = lm.sender_id
		LEFT JOIN chat_settings cs ON cs.user_id = $1 AND cs.peer_id = p.peer_id
		LEFT JOIN chat_settings ps ON ps.user_id = p.peer_id AND ps.peer_id = $1
		ORDER BY lm.created_at DESC NULLS LAST;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ChatThread{}
	for rows.Next() {
		var t ChatThread
		if err := rows.Scan(
			&t.PeerPlayerID, &t.PeerUsername,
			&t.LastMessage, &t.LastKind, &t.LastAmount, &t.LastSenderID, &t.LastAt,
			&t.UnreadCount, &t.Archived, &t.Muted, &t.Blocked, &t.BlockedByPeer, &t.IsFriend,
		); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func ListMessages(ctx context.Context, pool *pgxpool.Pool, userID, peerID int) ([]ChatMessage, error) {
	_, _ = pool.Exec(ctx, `
		UPDATE chat_messages SET read_at = now()
		WHERE sender_id = $1 AND recipient_id = $2 AND read_at IS NULL;
	`, peerID, userID)

	rows, err := pool.Query(ctx, `
		SELECT
			m.id, su.player_id, ru.player_id, m.kind, m.body,
			m.transfer_id, m.transfer_amount::float8, m.transfer_ref,
			m.reply_to_id, COALESCE(m.reply_preview, ''), COALESCE(m.check_code, ''), COALESCE(m.req_status, ''),
			m.reactions_json::text, m.read_at, m.created_at
		FROM chat_messages m
		JOIN users su ON su.id = m.sender_id
		JOIN users ru ON ru.id = m.recipient_id
		WHERE (m.sender_id = $1 AND m.recipient_id = $2)
		   OR (m.sender_id = $2 AND m.recipient_id = $1)
		ORDER BY m.id ASC
		LIMIT 200;
	`, userID, peerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		var reactRaw string
		if err := rows.Scan(
			&m.ID, &m.SenderPlayerID, &m.RecipientID, &m.Kind, &m.Body,
			&m.TransferID, &m.TransferAmount, &m.TransferRef,
			&m.ReplyToID, &m.ReplyPreview, &m.CheckCode, &m.ReqStatus,
			&reactRaw, &m.ReadAt, &m.CreatedAt,
		); err != nil {
			return nil, err
		}
		m.Reactions = map[string][]string{}
		if reactRaw != "" {
			_ = json.Unmarshal([]byte(reactRaw), &m.Reactions)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func InsertTextMessageWithReply(ctx context.Context, pool *pgxpool.Pool, senderID, recipientID int, senderPlayerID, recipientPlayerID, body string, replyToID *int64, replyPreview string) (ChatMessage, error) {
	clean := strings.TrimSpace(body)
	if clean == "" {
		return ChatMessage{}, ErrEmptyMessage
	}
	if len([]rune(clean)) > 1000 {
		clean = string([]rune(clean)[:1000])
	}
	preview := strings.TrimSpace(replyPreview)
	if len([]rune(preview)) > 110 {
		preview = string([]rune(preview)[:110])
	}
	blocked, err := IsBlockedEitherWay(ctx, pool, senderID, recipientID)
	if err != nil {
		return ChatMessage{}, err
	}
	if blocked {
		return ChatMessage{}, ErrBlocked
	}

	var m ChatMessage
	err = pool.QueryRow(ctx, `
		INSERT INTO chat_messages (sender_id, recipient_id, kind, body, reply_to_id, reply_preview)
		VALUES ($1, $2, 'text', $3, $4, $5)
		RETURNING id, kind, body, reply_to_id, reply_preview, created_at;
	`, senderID, recipientID, clean, replyToID, preview).Scan(&m.ID, &m.Kind, &m.Body, &m.ReplyToID, &m.ReplyPreview, &m.CreatedAt)
	if err != nil {
		return ChatMessage{}, err
	}
	m.SenderPlayerID = senderPlayerID
	m.RecipientID = recipientPlayerID
	m.Reactions = map[string][]string{}
	return m, nil
}

func InsertTextMessage(ctx context.Context, pool *pgxpool.Pool, senderID, recipientID int, senderPlayerID, recipientPlayerID, body string) (ChatMessage, error) {
	return InsertTextMessageWithReply(ctx, pool, senderID, recipientID, senderPlayerID, recipientPlayerID, body, nil, "")
}

func InsertRequestMessage(ctx context.Context, pool *pgxpool.Pool, senderID, recipientID int, senderPlayerID, recipientPlayerID string, amount float64, note string) (ChatMessage, error) {
	blocked, err := IsBlockedEitherWay(ctx, pool, senderID, recipientID)
	if err != nil {
		return ChatMessage{}, err
	}
	if blocked {
		return ChatMessage{}, ErrBlocked
	}
	var m ChatMessage
	err = pool.QueryRow(ctx, `
		INSERT INTO chat_messages (sender_id, recipient_id, kind, body, transfer_amount, req_status)
		VALUES ($1, $2, 'request', $3, $4, 'pending')
		RETURNING id, kind, body, transfer_amount::float8, req_status, created_at;
	`, senderID, recipientID, strings.TrimSpace(note), amount).Scan(
		&m.ID, &m.Kind, &m.Body, &m.TransferAmount, &m.ReqStatus, &m.CreatedAt,
	)
	if err != nil {
		return ChatMessage{}, err
	}
	m.SenderPlayerID = senderPlayerID
	m.RecipientID = recipientPlayerID
	m.Reactions = map[string][]string{}
	return m, nil
}

func GetRequestMessage(ctx context.Context, pool *pgxpool.Pool, msgID int64) (ChatMessage, int, int, error) {
	var m ChatMessage
	var senderID, recipientID int
	err := pool.QueryRow(ctx, `
		SELECT m.id, m.sender_id, m.recipient_id, su.player_id, ru.player_id, m.kind, m.body, m.transfer_amount::float8, COALESCE(m.req_status, ''), m.created_at
		FROM chat_messages m
		JOIN users su ON su.id = m.sender_id
		JOIN users ru ON ru.id = m.recipient_id
		WHERE m.id = $1 AND m.kind = 'request';
	`, msgID).Scan(&m.ID, &senderID, &recipientID, &m.SenderPlayerID, &m.RecipientID, &m.Kind, &m.Body, &m.TransferAmount, &m.ReqStatus, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatMessage{}, 0, 0, ErrMsgNotFound
	}
	return m, senderID, recipientID, err
}

func MarkRequestPaid(ctx context.Context, pool *pgxpool.Pool, msgID int64, transferID int, refCode string) error {
	_, err := pool.Exec(ctx, `
		UPDATE chat_messages SET req_status = 'paid', transfer_id = $2, transfer_ref = $3
		WHERE id = $1;
	`, msgID, transferID, refCode)
	return err
}

func InsertCheckMessage(ctx context.Context, pool *pgxpool.Pool, senderID, recipientID int, senderPlayerID, recipientPlayerID, checkCode string, amount float64, note string) (ChatMessage, error) {
	var m ChatMessage
	err := pool.QueryRow(ctx, `
		INSERT INTO chat_messages (sender_id, recipient_id, kind, body, transfer_amount, check_code, req_status)
		VALUES ($1, $2, 'check', $3, $4, $5, 'active')
		RETURNING id, kind, body, transfer_amount::float8, check_code, req_status, created_at;
	`, senderID, recipientID, strings.TrimSpace(note), amount, checkCode).Scan(
		&m.ID, &m.Kind, &m.Body, &m.TransferAmount, &m.CheckCode, &m.ReqStatus, &m.CreatedAt,
	)
	if err != nil {
		return ChatMessage{}, err
	}
	m.SenderPlayerID = senderPlayerID
	m.RecipientID = recipientPlayerID
	m.Reactions = map[string][]string{}
	return m, nil
}

func MarkCheckStatusByCode(ctx context.Context, pool *pgxpool.Pool, checkCode, status string) (int, int) {
	var senderID, recipientID int
	_ = pool.QueryRow(ctx, `
		UPDATE chat_messages SET req_status = $2
		WHERE check_code = $1 AND kind = 'check'
		RETURNING sender_id, recipient_id;
	`, checkCode, status).Scan(&senderID, &recipientID)
	return senderID, recipientID
}

func InsertTransferMessage(ctx context.Context, pool *pgxpool.Pool, senderID, recipientID int, senderPlayerID, recipientPlayerID string, transferID int, amount float64, refCode, note string) (ChatMessage, error) {
	var m ChatMessage
	tid := transferID
	err := pool.QueryRow(ctx, `
		INSERT INTO chat_messages (sender_id, recipient_id, kind, body, transfer_id, transfer_amount, transfer_ref)
		VALUES ($1, $2, 'transfer', $3, $4, $5, $6)
		RETURNING id, kind, body, transfer_amount::float8, transfer_ref, created_at;
	`, senderID, recipientID, strings.TrimSpace(note), transferID, amount, refCode).Scan(
		&m.ID, &m.Kind, &m.Body, &m.TransferAmount, &m.TransferRef, &m.CreatedAt,
	)
	if err != nil {
		return ChatMessage{}, err
	}
	m.SenderPlayerID = senderPlayerID
	m.RecipientID = recipientPlayerID
	m.TransferID = &tid
	m.Reactions = map[string][]string{}
	return m, nil
}

func ToggleReaction(ctx context.Context, pool *pgxpool.Pool, messageID int64, userID int, playerID, emoji string) (int, int, map[string][]string, error) {
	if !AllowedEmojis[emoji] {
		return 0, 0, nil, ErrInvalidEmoji
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, 0, nil, err
	}
	defer tx.Rollback(ctx)

	var senderID, recipientID int
	var reactRaw string
	err = tx.QueryRow(ctx, `
		SELECT sender_id, recipient_id, reactions_json::text
		FROM chat_messages WHERE id = $1 FOR UPDATE;
	`, messageID).Scan(&senderID, &recipientID, &reactRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, nil, ErrMsgNotFound
	}
	if err != nil {
		return 0, 0, nil, err
	}
	if userID != senderID && userID != recipientID {
		return 0, 0, nil, ErrMsgNotFound
	}

	reactions := map[string][]string{}
	if reactRaw != "" {
		_ = json.Unmarshal([]byte(reactRaw), &reactions)
	}
	list := reactions[emoji]
	found := false
	next := make([]string, 0, len(list)+1)
	for _, id := range list {
		if id == playerID {
			found = true
			continue
		}
		next = append(next, id)
	}
	if !found {
		next = append(next, playerID)
	}
	if len(next) == 0 {
		delete(reactions, emoji)
	} else {
		reactions[emoji] = next
	}

	encoded, err := json.Marshal(reactions)
	if err != nil {
		return 0, 0, nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_messages SET reactions_json = $2::jsonb WHERE id = $1;`, messageID, string(encoded)); err != nil {
		return 0, 0, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, nil, err
	}
	return senderID, recipientID, reactions, nil
}

// DeleteMessage removes only the chat message row. Linked transfers, checks and
// requests stay intact, so deleting a money message never reverts funds.
func DeleteMessage(ctx context.Context, pool *pgxpool.Pool, messageID int64, userID int) (int, int, error) {
	var senderID, recipientID int
	err := pool.QueryRow(ctx, `
		DELETE FROM chat_messages
		WHERE id = $1 AND (sender_id = $2 OR recipient_id = $2)
		RETURNING sender_id, recipient_id;
	`, messageID, userID).Scan(&senderID, &recipientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, ErrMsgNotFound
	}
	return senderID, recipientID, err
}

func PeerIsFriend(ctx context.Context, pool *pgxpool.Pool, userID, peerID int) bool {
	return isFriend(ctx, pool, userID, peerID)
}
