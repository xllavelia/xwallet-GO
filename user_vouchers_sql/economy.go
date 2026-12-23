package user_vouchers_sql

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"time"
)

const (
	TierLight  = "light"
	TierMedium = "medium"
	TierHeavy  = "heavy"

	LightGiftInterval = 72 * time.Hour // Every 3 days
	CardDesignCompUSD = 300.0
	FreeTradeCapUSD   = 100000.0 // Soft cap so legacy fee checks always cover fees cleanly
)

type RewardSpec struct {
	VoucherType     string
	Tier            string
	CreditAmount    *float64
	LimitAmount     *float64
	DurationSeconds *int
	Meta            json.RawMessage
	ExpiresIn       time.Duration
}

func ptrFloat(v float64) *float64 { return &v }
func ptrInt(v int) *int           { return &v }

func randInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

func pickFloat(values []float64) float64 {
	return values[randInt(len(values))]
}

func pickInt(values []int) int {
	return values[randInt(len(values))]
}

func GenerateSerialCode(tier string) string {
	prefix := "LT"
	if tier == TierMedium {
		prefix = "MD"
	} else if tier == TierHeavy {
		prefix = "HV"
	}
	n := randInt(900000) + 100000
	return fmt.Sprintf("XVR-%s-%06d", prefix, n)
}

func DefaultTierExpiry(tier string) time.Duration {
	switch tier {
	case TierHeavy:
		return 45 * 24 * time.Hour
	case TierMedium:
		return 30 * 24 * time.Hour
	default:
		return 14 * 24 * time.Hour
	}
}

func DefaultGiftTitle(tier string) string {
	switch tier {
	case TierHeavy:
		return "Heavy Gift"
	case TierMedium:
		return "Medium Gift"
	default:
		return "Light Gift"
	}
}

// FallbackStockPrices used only if stockoracle has not finished its first poll yet.
var FallbackStockPrices = map[string]float64{
	"AAPL": 225, "MSFT": 420, "GOOGL": 175, "AMZN": 195, "NVDA": 135,
	"META": 580, "TSLA": 250, "AVGO": 175, "ORCL": 170, "CRM": 310,
	"ADBE": 510, "NFLX": 760, "AMD": 150, "INTC": 23, "CSCO": 56,
	"IBM": 220, "UBER": 78, "SHOP": 88, "SPOT": 390, "PYPL": 82,
}

type stockCatalogEntry struct {
	Symbol string
	Name   string
	Color  string
}

var stockCatalog = []stockCatalogEntry{
	{"AAPL", "Apple", "#a3aaae"},
	{"MSFT", "Microsoft", "#00a4ef"},
	{"GOOGL", "Alphabet", "#4285f4"},
	{"AMZN", "Amazon", "#ff9900"},
	{"NVDA", "Nvidia", "#76b900"},
	{"META", "Meta", "#0866ff"},
	{"TSLA", "Tesla", "#e82127"},
	{"AVGO", "Broadcom", "#cc092f"},
	{"ORCL", "Oracle", "#f80000"},
	{"CRM", "Salesforce", "#00a1e0"},
	{"ADBE", "Adobe", "#ff0000"},
	{"NFLX", "Netflix", "#e50914"},
	{"AMD", "AMD", "#ed1c24"},
	{"INTC", "Intel", "#0071c5"},
	{"CSCO", "Cisco", "#1ba0d7"},
	{"IBM", "IBM", "#054ada"},
	{"UBER", "Uber", "#dddddd"},
	{"SHOP", "Shopify", "#95bf47"},
	{"SPOT", "Spotify", "#1db954"},
	{"PYPL", "PayPal", "#0f9ee8"},
}

func lookupStockEntry(symbol string) (stockCatalogEntry, bool) {
	for _, s := range stockCatalog {
		if s.Symbol == symbol {
			return s, true
		}
	}
	return stockCatalogEntry{}, false
}

func randomStockMeta(usdValue float64) json.RawMessage {
	// Light/Medium pick across catalog; Heavy leans toward blue-chip leaders.
	pool := stockCatalog
	if usdValue >= 50 && len(pool) >= 8 {
		pool = pool[:8]
	}
	s := pool[randInt(len(pool))]
	b, _ := json.Marshal(map[string]any{
		"symbol": s.Symbol,
		"name":   s.Name,
		"color":  s.Color,
		"value":  usdValue,
	})
	return b
}

func nftMeta(rarity, label string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{
		"rarity": rarity,
		"label":  label,
	})
	return b
}

func cardDesignMeta() json.RawMessage {
	b, _ := json.Marshal(map[string]any{
		"pool":            "battlepass",
		"compensationUsd": CardDesignCompUSD,
		"label":           "Battle Pass Card Design",
	})
	return b
}

// RollVoucherReward rolls a server-side reward according to the Xavero Vouchers economy.
// Light:  fee_free 26% (2/3/4d) | ref_xp 20% (+10/+20) | usdt 24% ($5/$10/$15) | nft 15% (common) | stock 15% ($10/$15/$20)
// Medium: ~1.7x rounded        | ref_xp 20% (+17/+34) | usdt 24% ($10/$17/$25)| nft 15% (uncommon)| stock 15% ($17/$25/$35)
// Heavy:  usdt 38% ($50/$100/$200) | card_design 28% ($300 comp) | nft 16% (epic 65% / mythic 35%) | fee_free 10% (14/21d) | stock 8% ($50/$75/$100)
func RollVoucherReward(tier string) RewardSpec {
	if tier != TierMedium && tier != TierHeavy {
		tier = TierLight
	}
	roll := randInt(100)
	exp := DefaultTierExpiry(tier)

	switch tier {
	case TierLight:
		switch {
		case roll < 26:
			days := pickInt([]int{2, 3, 4})
			return RewardSpec{
				VoucherType:     "fee_free",
				Tier:            tier,
				LimitAmount:     ptrFloat(FreeTradeCapUSD),
				DurationSeconds: ptrInt(days * 86400),
				ExpiresIn:       exp,
			}
		case roll < 46:
			xp := pickFloat([]float64{10, 20})
			return RewardSpec{
				VoucherType:  "ref_xp_credit",
				Tier:         tier,
				CreditAmount: ptrFloat(xp),
				ExpiresIn:    exp,
			}
		case roll < 70:
			usd := pickFloat([]float64{5, 10, 15})
			return RewardSpec{
				VoucherType:  "usdt_credit",
				Tier:         tier,
				CreditAmount: ptrFloat(usd),
				ExpiresIn:    exp,
			}
		case roll < 85:
			return RewardSpec{
				VoucherType: "nft_gift",
				Tier:        tier,
				Meta:        nftMeta("common", "Common NFT"),
				ExpiresIn:   exp,
			}
		default:
			usd := pickFloat([]float64{10, 15, 20})
			return RewardSpec{
				VoucherType:  "stock_grant",
				Tier:         tier,
				CreditAmount: ptrFloat(usd),
				Meta:         randomStockMeta(usd),
				ExpiresIn:    exp,
			}
		}

	case TierMedium:
		switch {
		case roll < 26:
			days := pickInt([]int{3, 5, 7})
			return RewardSpec{
				VoucherType:     "fee_free",
				Tier:            tier,
				LimitAmount:     ptrFloat(FreeTradeCapUSD),
				DurationSeconds: ptrInt(days * 86400),
				ExpiresIn:       exp,
			}
		case roll < 46:
			xp := pickFloat([]float64{17, 34})
			return RewardSpec{
				VoucherType:  "ref_xp_credit",
				Tier:         tier,
				CreditAmount: ptrFloat(xp),
				ExpiresIn:    exp,
			}
		case roll < 70:
			usd := pickFloat([]float64{10, 17, 25})
			return RewardSpec{
				VoucherType:  "usdt_credit",
				Tier:         tier,
				CreditAmount: ptrFloat(usd),
				ExpiresIn:    exp,
			}
		case roll < 85:
			return RewardSpec{
				VoucherType: "nft_gift",
				Tier:        tier,
				Meta:        nftMeta("uncommon", "Uncommon NFT"),
				ExpiresIn:   exp,
			}
		default:
			usd := pickFloat([]float64{17, 25, 35})
			return RewardSpec{
				VoucherType:  "stock_grant",
				Tier:         tier,
				CreditAmount: ptrFloat(usd),
				Meta:         randomStockMeta(usd),
				ExpiresIn:    exp,
			}
		}

	default: // TierHeavy
		switch {
		case roll < 38:
			sub := randInt(100)
			usd := 50.0
			if sub >= 87 {
				usd = 200.0
			} else if sub >= 55 {
				usd = 100.0
			}
			return RewardSpec{
				VoucherType:  "usdt_credit",
				Tier:         tier,
				CreditAmount: ptrFloat(usd),
				ExpiresIn:    exp,
			}
		case roll < 66:
			return RewardSpec{
				VoucherType:  "card_design",
				Tier:         tier,
				CreditAmount: ptrFloat(CardDesignCompUSD),
				Meta:         cardDesignMeta(),
				ExpiresIn:    exp,
			}
		case roll < 82:
			rarity := "epic"
			label := "Epic NFT"
			if randInt(100) < 35 {
				rarity = "mythic"
				label = "Mythic NFT"
			}
			return RewardSpec{
				VoucherType: "nft_gift",
				Tier:        tier,
				Meta:        nftMeta(rarity, label),
				ExpiresIn:   exp,
			}
		case roll < 92:
			days := pickInt([]int{14, 21})
			return RewardSpec{
				VoucherType:     "fee_free",
				Tier:            tier,
				LimitAmount:     ptrFloat(FreeTradeCapUSD),
				DurationSeconds: ptrInt(days * 86400),
				ExpiresIn:       exp,
			}
		default:
			usd := pickFloat([]float64{50, 75, 100})
			return RewardSpec{
				VoucherType:  "stock_grant",
				Tier:         tier,
				CreditAmount: ptrFloat(usd),
				Meta:         randomStockMeta(usd),
				ExpiresIn:    exp,
			}
		}
	}
}
