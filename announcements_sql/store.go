package announcements_sql

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	MaxTitleLen = 120
	MaxBodyLen  = 2000
)

var (
	ErrNotFound   = errors.New("announcement not found")
	ErrEmptyTitle = errors.New("title is required")
	ErrEmptyBody  = errors.New("text is required")
	ErrTitleLong  = errors.New("title is too long")
	ErrBodyLong   = errors.New("text is too long")
)

type Announcement struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

type AdminAnnouncement struct {
	Announcement
	DismissedCount int `json:"dismissedCount"`
}

type AdminList struct {
	Items      []AdminAnnouncement
	TotalUsers int
}

func normalize(title string, body string) (string, string, error) {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if title == "" {
		return "", "", ErrEmptyTitle
	}
	if body == "" {
		return "", "", ErrEmptyBody
	}
	if utf8.RuneCountInString(title) > MaxTitleLen {
		return "", "", ErrTitleLong
	}
	if utf8.RuneCountInString(body) > MaxBodyLen {
		return "", "", ErrBodyLong
	}
	return title, body, nil
}

// ListActiveForUser возвращает новости, которые пользователь ещё не закрывал.
// Свежие — первыми: очередь на главной совпадает с порядком списка в админке.
func ListActiveForUser(ctx context.Context, pool *pgxpool.Pool, userID int) ([]Announcement, error) {
	rows, err := pool.Query(ctx, `
		SELECT a.id, a.title, a.body, a.created_at
		FROM announcements a
		WHERE NOT EXISTS (
			SELECT 1 FROM announcement_dismissals d
			WHERE d.announcement_id = a.id AND d.user_id = $1
		)
		ORDER BY a.created_at DESC, a.id DESC;
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []Announcement{}
	for rows.Next() {
		var a Announcement
		if err := rows.Scan(&a.ID, &a.Title, &a.Body, &a.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// ListAll возвращает все объявления без учёта закрытий пользователями.
// Используется для архива новостей в Community: просмотр не влияет на статистику.
func ListAll(ctx context.Context, pool *pgxpool.Pool) ([]Announcement, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, title, body, created_at
		FROM announcements
		ORDER BY created_at DESC, id DESC;
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []Announcement{}
	for rows.Next() {
		var a Announcement
		if err := rows.Scan(&a.ID, &a.Title, &a.Body, &a.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// Dismiss идемпотентно отмечает новость закрытой для пользователя.
// Повторное закрытие уже закрытой новости не ошибка; несуществующий id — ErrNotFound.
func Dismiss(ctx context.Context, pool *pgxpool.Pool, userID int, announcementID int64) error {
	tag, err := pool.Exec(ctx, `
		INSERT INTO announcement_dismissals (announcement_id, user_id)
		SELECT a.id, $2 FROM announcements a WHERE a.id = $1
		ON CONFLICT (announcement_id, user_id) DO NOTHING;
	`, announcementID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM announcements WHERE id = $1);`, announcementID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func Create(ctx context.Context, pool *pgxpool.Pool, title string, body string) (Announcement, error) {
	title, body, err := normalize(title, body)
	if err != nil {
		return Announcement{}, err
	}
	var a Announcement
	err = pool.QueryRow(ctx, `
		INSERT INTO announcements (title, body)
		VALUES ($1, $2)
		RETURNING id, title, body, created_at;
	`, title, body).Scan(&a.ID, &a.Title, &a.Body, &a.CreatedAt)
	return a, err
}

// ListForAdmin отдаёт все объявления со счётчиком пользователей, которые их закрыли.
func ListForAdmin(ctx context.Context, pool *pgxpool.Pool) (AdminList, error) {
	out := AdminList{Items: []AdminAnnouncement{}}

	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM users;`).Scan(&out.TotalUsers); err != nil {
		return AdminList{}, err
	}

	rows, err := pool.Query(ctx, `
		SELECT a.id, a.title, a.body, a.created_at,
		       (SELECT COUNT(*) FROM announcement_dismissals d WHERE d.announcement_id = a.id)
		FROM announcements a
		ORDER BY a.created_at DESC, a.id DESC;
	`)
	if err != nil {
		return AdminList{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var a AdminAnnouncement
		if err := rows.Scan(&a.ID, &a.Title, &a.Body, &a.CreatedAt, &a.DismissedCount); err != nil {
			return AdminList{}, err
		}
		out.Items = append(out.Items, a)
	}
	return out, rows.Err()
}

// ResetDismissals снимает отметки о закрытии со всех пользователей —
// объявление снова появится у каждого при следующем входе на главную.
func ResetDismissals(ctx context.Context, pool *pgxpool.Pool, announcementID int64) (int, error) {
	var removed int
	var exists bool
	err := pool.QueryRow(ctx, `
		WITH deleted AS (
			DELETE FROM announcement_dismissals WHERE announcement_id = $1 RETURNING 1
		)
		SELECT (SELECT COUNT(*) FROM deleted), EXISTS(SELECT 1 FROM announcements WHERE id = $1);
	`, announcementID).Scan(&removed, &exists)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, ErrNotFound
	}
	return removed, nil
}

func Delete(ctx context.Context, pool *pgxpool.Pool, announcementID int64) error {
	tag, err := pool.Exec(ctx, `DELETE FROM announcements WHERE id = $1;`, announcementID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
