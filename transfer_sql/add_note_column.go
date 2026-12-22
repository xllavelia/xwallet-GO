package transfer_sql

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AddNoteColumn добавляет комментарий к переводу (до 40 символов).
func AddNoteColumn(ctx context.Context, pool *pgxpool.Pool) error {
	sqlQuery := `ALTER TABLE transfers ADD COLUMN IF NOT EXISTS note VARCHAR(40) NOT NULL DEFAULT '';`
	_, err := pool.Exec(ctx, sqlQuery)

	return err
}
