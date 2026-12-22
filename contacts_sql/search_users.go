package contacts_sql

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// escapeLike экранирует спецсимволы LIKE, чтобы «%» и «_» в запросе искались буквально.
func escapeLike(q string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
}

func avatarDataURL(thumb []byte) string {
	if len(thumb) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(thumb)
}

// SearchUsers ищет игроков по имени или ID (не больше 9). Пустой запрос отдаёт
// подборку зарегистрированных игроков: сначала контакты (свежие выше), затем
// остальные по алфавиту. Забаненные и сам отправитель в выдачу не попадают.
// Аватарка берётся из avatar_thumb (миниатюра для списков) в виде data URL.
func SearchUsers(ctx context.Context, pool *pgxpool.Pool, query string, requestingUserID int) ([]UserSearchResult, error) {
	q := escapeLike(strings.TrimSpace(query))
	sqlQuery := `
	SELECT u.player_id, u.username, (c.id IS NOT NULL) AS is_contact,
	       COALESCE(p.avatar_thumb, ''::bytea) AS avatar_thumb
	FROM users u
	LEFT JOIN user_profiles p ON p.user_id = u.id
	LEFT JOIN contacts c ON c.user_id = $2 AND c.contact_user_id = u.id
	WHERE u.id != $2
	  AND NOT (
	    u.banned OR EXISTS (
	      SELECT 1 FROM banned_devices bd
	      WHERE bd.device_id = u.device_id AND u.device_id IS NOT NULL AND u.device_id <> ''
	    )
	  )
	  AND ($1 = ''
	       OR u.player_id ILIKE '%' || $1 || '%' ESCAPE E'\\'
	       OR u.username ILIKE '%' || $1 || '%' ESCAPE E'\\')
	ORDER BY (c.id IS NOT NULL) DESC,
	         c.created_at DESC NULLS LAST,
	         lower(u.username) ASC,
	         u.player_id ASC
	LIMIT 9;
	`

	rows, err := pool.Query(ctx, sqlQuery, q, requestingUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []UserSearchResult{}
	for rows.Next() {
		var r UserSearchResult
		var thumb []byte
		if err := rows.Scan(&r.PlayerID, &r.Username, &r.IsContact, &thumb); err != nil {
			return nil, err
		}
		r.AvatarURL = avatarDataURL(thumb)
		result = append(result, r)
	}

	return result, rows.Err()
}
