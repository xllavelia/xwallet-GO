package contacts_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func ListContacts(ctx context.Context, pool *pgxpool.Pool, userID int) ([]ContactItem, error) {
	sqlQuery := `
	SELECT u.player_id, u.username, COALESCE(p.avatar_thumb, ''::bytea) AS avatar_thumb
	FROM contacts c
	JOIN users u ON u.id = c.contact_user_id
	LEFT JOIN user_profiles p ON p.user_id = u.id
	WHERE c.user_id = $1
	ORDER BY c.created_at DESC
	LIMIT 9;
	`
	rows, err := pool.Query(ctx, sqlQuery, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []ContactItem{}
	for rows.Next() {
		var c ContactItem
		var thumb []byte
		if err := rows.Scan(&c.PlayerID, &c.Username, &thumb); err != nil {
			return nil, err
		}
		c.AvatarURL = avatarDataURL(thumb)
		result = append(result, c)
	}

	return result, rows.Err()
}
