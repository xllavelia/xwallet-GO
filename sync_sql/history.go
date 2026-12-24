package sync_sql

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"
)

type historyFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func roundCents(v float64) float64 {
	return math.Round(v*100) / 100
}

func historyUSD(v float64) string {
	return fmt.Sprintf("$%.2f", v)
}

func historyTitle(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// recordSyncEventTx stores a major Sync operation for the History feed.
// The caller owns the transaction, so the event is atomic with the operation.
func recordSyncEventTx(ctx context.Context, tx pgx.Tx, userID int, kind, title, asset string, amount float64, facts ...historyFact) error {
	if facts == nil {
		facts = []historyFact{}
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO sync_events (user_id, kind, title, asset, amount, facts)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb);
	`, userID, kind, title, asset, amount, string(raw))
	return err
}

func recordClaimEventsTx(ctx context.Context, tx pgx.Tx, userID int, moduleNames []string, deltas map[string]float64) error {
	title := "Sync yield claimed"
	if len(moduleNames) == 1 {
		title = "Claimed " + moduleNames[0]
	}
	baseFacts := []historyFact{}
	if len(moduleNames) == 1 {
		baseFacts = append(baseFacts, historyFact{Label: "Module", Value: moduleNames[0]})
	} else if len(moduleNames) > 0 && len(moduleNames) <= 4 {
		baseFacts = append(baseFacts, historyFact{Label: "Modules", Value: strings.Join(moduleNames, ", ")})
	} else {
		baseFacts = append(baseFacts, historyFact{Label: "Nodes", Value: fmt.Sprintf("%d", len(moduleNames))})
	}

	usdtCredit := roundCents(deltas["usdt"] + deltas["stock"] + deltas["voucher"] + deltas["nft"])
	if usdtCredit > 0 {
		facts := append([]historyFact{}, baseFacts...)
		if v := roundCents(deltas["usdt"]); v > 0 {
			facts = append(facts, historyFact{Label: "Direct USDT", Value: historyUSD(v)})
		}
		if v := roundCents(deltas["stock"]); v > 0 {
			facts = append(facts, historyFact{Label: "Stock yield", Value: historyUSD(v)})
		}
		if v := roundCents(deltas["voucher"]); v > 0 {
			facts = append(facts, historyFact{Label: "Voucher yield (1:1)", Value: historyUSD(v)})
		}
		if v := roundCents(deltas["nft"]); v > 0 {
			facts = append(facts, historyFact{Label: "NFT shard yield (1:1)", Value: historyUSD(v)})
		}
		if err := recordSyncEventTx(ctx, tx, userID, "claim", title, "USD", usdtCredit, facts...); err != nil {
			return err
		}
	}

	if lavx := roundCents(deltas["lavx"]); lavx > 0 {
		facts := append([]historyFact{}, baseFacts...)
		facts = append(facts, historyFact{Label: "Yield", Value: "LAVX"})
		if err := recordSyncEventTx(ctx, tx, userID, "claim", title, "LAVX", lavx, facts...); err != nil {
			return err
		}
	}

	if xp := roundCents(deltas["xp"]); xp > 0 {
		facts := append([]historyFact{}, baseFacts...)
		facts = append(facts, historyFact{Label: "Yield", Value: "Battle Pass XP"})
		if err := recordSyncEventTx(ctx, tx, userID, "claim", title, "XP", xp, facts...); err != nil {
			return err
		}
	}
	return nil
}
