package announcements_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateSchema создаёт таблицы новостных объявлений и отметок о закрытии.
// Отметка живёт парой (объявление, пользователь): закрыл один раз — больше не показываем,
// а админский сброс просто удаляет эти отметки для нужного объявления.
func MigrateSchema(ctx context.Context, pool *pgxpool.Pool) error {
	sqlQuery := `
CREATE TABLE IF NOT EXISTS announcements(
	id BIGSERIAL PRIMARY KEY,
	title TEXT NOT NULL,
	body TEXT NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS announcement_dismissals(
	announcement_id BIGINT NOT NULL REFERENCES announcements(id) ON DELETE CASCADE,
	user_id INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	dismissed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (announcement_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_announcement_dismissals_announcement
	ON announcement_dismissals (announcement_id);
`
	_, err := pool.Exec(ctx, sqlQuery)
	return err
}
