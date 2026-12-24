package battlepass_sql

import (
	"xwallet-server/sync_sql"
)

// bpAPIKey — API-ключ модуля Sync как награда Battle Pass.
func bpAPIKey(catalogID string) BPReward {
	spec, ok := sync_sql.FindModule(catalogID)
	if !ok {
		panic("invalid battle pass module key " + catalogID)
	}
	return BPReward{
		Kind:      "api_key",
		Value:     spec.Price,
		Rarity:    spec.Rarity,
		CatalogID: spec.CatalogID,
		Label:     spec.Name + " API Key",
		Display:   spec.Name + " key",
	}
}

func bpAPIKeyEntry(catalogID string, chance int) BPCaseEntry {
	reward := bpAPIKey(catalogID)
	return BPCaseEntry{
		Kind:      reward.Kind,
		Value:     reward.Value,
		CatalogID: reward.CatalogID,
		Label:     reward.Label,
		Display:   reward.Display,
		Chance:    chance,
	}
}

// API-ключи Sync добавляются к существующим наградам уровней, не заменяя их.
var bpAPIKeyRewards = map[int]BPLevelRewards{
	5:  {Free: []BPReward{bpAPIKey("xp-pulse")}},
	8:  {Pass: []BPReward{bpAPIKey("cash-nano")}},
	13: {Free: []BPReward{bpAPIKey("lavx-relay")}},
	18: {Pass: []BPReward{bpAPIKey("vch-mint")}},
	23: {Free: []BPReward{bpAPIKey("equity-tap")}},
	28: {Pass: []BPReward{bpAPIKey("cash-blade")}},
	33: {Free: []BPReward{bpAPIKey("nft-forge")}},
	38: {Pass: []BPReward{bpAPIKey("lavx-core")}},
	43: {Free: []BPReward{bpAPIKey("vch-vault")}},
	46: {Pass: []BPReward{bpAPIKey("cash-obsidian")}},
	48: {Free: []BPReward{bpAPIKey("nft-apex")}},
	50: {Pass: []BPReward{bpAPIKey("xavero-root")}},
}

func init() {
	for level, r := range bpAPIKeyRewards {
		BPPassRewards[level-1].Free = append(BPPassRewards[level-1].Free, r.Free...)
		BPPassRewards[level-1].Pass = append(BPPassRewards[level-1].Pass, r.Pass...)
	}
}
