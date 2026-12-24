package user_vouchers_sql

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func MigrateTimedVoucherTypes(ctx context.Context, pool *pgxpool.Pool) error {
	sqlQuery := fmt.Sprintf(`
	ALTER TABLE user_vouchers DROP CONSTRAINT IF EXISTS user_vouchers_type_check;
	ALTER TABLE user_vouchers ADD CONSTRAINT user_vouchers_type_check
		CHECK (voucher_type IN (%s));
	`, allowedVoucherTypesSQL)
	_, err := pool.Exec(ctx, sqlQuery)
	return err
}
