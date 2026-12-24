package rewards_sql

import (
	"strings"
	"time"

	"xwallet-server/sync_sql"
)

const (
	TrackDays = 30
	Cooldown  = 24 * time.Hour
)

type RewardComponent struct {
	Kind      string  `json:"kind"`
	Value     float64 `json:"value"`
	Rarity    string  `json:"rarity,omitempty"`
	CatalogID string  `json:"catalogId,omitempty"`
	Label     string  `json:"label,omitempty"`
}

type DayReward struct {
	Day        int               `json:"day"`
	Components []RewardComponent `json:"components"`
}

func CatalogFor(track string) []DayReward {
	switch track {
	case "start":
		return startCatalog
	case "pro":
		return proCatalog
	}
	return nil
}

func usdt(v float64) RewardComponent    { return RewardComponent{Kind: "usdt", Value: v} }
func lavx(v float64) RewardComponent    { return RewardComponent{Kind: "lavx", Value: v} }
func voucher(v float64) RewardComponent { return RewardComponent{Kind: "voucher", Value: v} }
func refXp(v float64) RewardComponent   { return RewardComponent{Kind: "ref_xp", Value: v} }
func passXp(v float64) RewardComponent  { return RewardComponent{Kind: "pass_xp", Value: v} }
func nft(r string) RewardComponent      { return RewardComponent{Kind: "nft", Value: 1, Rarity: r} }
func apiKey(catalogID string) RewardComponent {
	spec, ok := sync_sql.FindModule(catalogID)
	if !ok {
		return RewardComponent{Kind: "api_key", CatalogID: catalogID, Label: "SYNC " + strings.ToUpper(catalogID) + " KEY"}
	}
	return RewardComponent{
		Kind:      "api_key",
		Value:     spec.Price,
		Rarity:    spec.Rarity,
		CatalogID: spec.CatalogID,
		Label:     spec.Name + " API KEY",
	}
}

func day(n int, comps ...RewardComponent) DayReward {
	return DayReward{Day: n, Components: comps}
}

var startCatalog = []DayReward{
	day(1, usdt(10)),
	day(2, passXp(200)),
	day(3, usdt(3)),
	day(4, refXp(5)),
	day(5, voucher(1), apiKey("xp-pulse")),
	day(6, lavx(2)),
	day(7, usdt(3), nft("common")),
	day(8, passXp(300)),
	day(9, usdt(3)),
	day(10, lavx(2)),
	day(11, refXp(10)),
	day(12, usdt(3)),
	day(13, passXp(300)),
	day(14, voucher(2), nft("uncommon"), apiKey("cash-nano")),
	day(15, usdt(10)),
	day(16, lavx(2)),
	day(17, refXp(10)),
	day(18, usdt(3)),
	day(19, passXp(400)),
	day(20, voucher(2), apiKey("lavx-relay")),
	day(21, usdt(3), nft("uncommon")),
	day(22, lavx(2)),
	day(23, refXp(15)),
	day(24, usdt(3)),
	day(25, passXp(500)),
	day(26, voucher(3), apiKey("vch-mint")),
	day(27, usdt(3)),
	day(28, lavx(2)),
	day(29, refXp(20)),
	day(30, usdt(25), lavx(5), nft("rare"), apiKey("cash-blade")),
}

var proCatalog = []DayReward{
	day(1, usdt(20)),
	day(2, passXp(500)),
	day(3, usdt(5)),
	day(4, refXp(15)),
	day(5, voucher(3), apiKey("cash-nano")),
	day(6, lavx(3)),
	day(7, usdt(5), nft("uncommon")),
	day(8, passXp(600)),
	day(9, usdt(1.50)),
	day(10, lavx(3), apiKey("xp-pulse")),
	day(11, refXp(20)),
	day(12, usdt(5)),
	day(13, passXp(600)),
	day(14, voucher(3), nft("rare"), apiKey("vch-mint")),
	day(15, usdt(5)),
	day(16, lavx(3)),
	day(17, refXp(25)),
	day(18, usdt(5)),
	day(19, passXp(800)),
	day(20, voucher(2), apiKey("equity-tap")),
	day(21, usdt(5), nft("rare")),
	day(22, lavx(3)),
	day(23, refXp(25)),
	day(24, usdt(5)),
	day(25, passXp(1000)),
	day(26, voucher(4), apiKey("nft-forge")),
	day(27, usdt(5)),
	day(28, lavx(5)),
	day(29, refXp(40)),
	day(30, usdt(50), lavx(10), voucher(5), passXp(1400), nft("epic"), apiKey("lavx-core")),
}
