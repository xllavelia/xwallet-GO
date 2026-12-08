package nord_sql

import (
	"context"

	"xwallet-server/battlepass_sql"

	"github.com/jackc/pgx/v5"
)

func init() {
	battlepass_sql.NordGrantHook = GrantComponentTx
}

// GrantComponentTx is used by the Battle Pass to hand out NORD parts.
// It reuses the same inventory table as shop purchases.
func GrantComponentTx(ctx context.Context, tx pgx.Tx, userID int, componentID string) error {
	if _, ok := GetComponent(componentID); !ok {
		return ErrUnknownComponent
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO nord_inventory (user_id, component_id, qty)
		VALUES ($1, $2, 1)
		ON CONFLICT (user_id, component_id)
		DO UPDATE SET qty = nord_inventory.qty + 1;
	`, userID, componentID)
	return err
}
