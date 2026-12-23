package nft_sql

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// GrantRandomByRarityTx mints a random NFT of the requested rarity inside an existing transaction.
// If the requested rarity is completely sold out, it falls back to any available template.
func GrantRandomByRarityTx(ctx context.Context, tx pgx.Tx, userID int, rarity, source string) (*ItemView, error) {
	templateID, err := pickTemplate(ctx, tx, rarity, -1, false)
	if errors.Is(err, ErrSoldOut) {
		var fallback string
		qErr := tx.QueryRow(ctx, `
			SELECT t.id FROM nft_templates t
			WHERE t.minted < t.supply
			ORDER BY CASE t.rarity
				WHEN 'common' THEN 1
				WHEN 'uncommon' THEN 2
				WHEN 'rare' THEN 3
				WHEN 'epic' THEN 4
				WHEN 'mythic' THEN 5
				ELSE 6
			END, random()
			LIMIT 1;
		`).Scan(&fallback)
		if qErr != nil {
			if errors.Is(qErr, pgx.ErrNoRows) {
				return nil, ErrSoldOut
			}
			return nil, qErr
		}
		templateID = fallback
	} else if err != nil {
		return nil, err
	}

	itemID, _, err := mintTx(ctx, tx, userID, templateID, source)
	if err != nil {
		return nil, err
	}
	return ItemByID(ctx, tx, itemID)
}
