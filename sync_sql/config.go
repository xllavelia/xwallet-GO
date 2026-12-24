package sync_sql

const (
	GridTotalSlots      = 12
	GridInitialUnlocked = 8
	OfflineCapHours     = 12.0
	SellRefundRatio     = 0.60
	MaxPluginsPerNode   = 2
	MaxLogsPerUser      = 80
)

var SlotUnlockPrices = map[int]float64{
	8:  180,
	9:  320,
	10: 540,
	11: 900,
}

type ModuleSpec struct {
	CatalogID string  `json:"catalogId"`
	Name      string  `json:"name"`
	Code      string  `json:"code"`
	Rarity    string  `json:"rarity"`
	YieldType string  `json:"yieldType"`
	Price     float64 `json:"price"`
	BaseRate  float64 `json:"baseRate"`
	CycleSec  int     `json:"cycleSec"`
	Region    string  `json:"region"`
	Protocol  string  `json:"protocol"`
	Desc      string  `json:"desc"`
}

type PluginSpec struct {
	PluginID    string   `json:"pluginId"`
	Name        string   `json:"name"`
	Short       string   `json:"short"`
	Tag         string   `json:"tag"`
	Rarity      string   `json:"rarity"`
	Price       float64  `json:"price"`
	BonusPct    float64  `json:"bonusPct"`
	FallbackPct float64  `json:"fallbackPct"`
	AppliesTo   []string `json:"appliesTo"` // empty means "all"
	Desc        string   `json:"desc"`
}

var ModuleCatalog = []ModuleSpec{
	{CatalogID: "cash-nano", Name: "CASH.NANO", Code: "MOD-01", Rarity: "common", YieldType: "usdt", Price: 90, BaseRate: 1.35, CycleSec: 12, Region: "FRA-01", Protocol: "REST/TLS", Desc: "Entry-level stablecoin settlement daemon."},
	{CatalogID: "xp-pulse", Name: "XP.PULSE", Code: "MOD-02", Rarity: "common", YieldType: "xp", Price: 75, BaseRate: 54, CycleSec: 10, Region: "AMS-02", Protocol: "WS/2", Desc: "Lightweight telemetry relay generating Battle Pass XP."},
	{CatalogID: "lavx-relay", Name: "LAVX.RELAY", Code: "MOD-03", Rarity: "rare", YieldType: "lavx", Price: 210, BaseRate: 2.55, CycleSec: 14, Region: "ZRH-01", Protocol: "gRPC", Desc: "Dedicated Xavero ledger relay minting LAVX rewards."},
	{CatalogID: "vch-mint", Name: "VCH.MINT", Code: "MOD-04", Rarity: "rare", YieldType: "voucher", Price: 240, BaseRate: 1.08, CycleSec: 18, Region: "LON-04", Protocol: "REST/TLS", Desc: "Compiles voucher fragments for zero-fee trading perks; vouchers settle to USDT 1:1."},
	{CatalogID: "equity-tap", Name: "EQ.TAP", Code: "MOD-05", Rarity: "rare", YieldType: "stock", Price: 260, BaseRate: 3.45, CycleSec: 15, Region: "NYC-03", Protocol: "FIX/4.4", Desc: "Direct market feed indexing fractional equity yield."},
	{CatalogID: "cash-blade", Name: "CASH.BLADE", Code: "MOD-06", Rarity: "epic", YieldType: "usdt", Price: 460, BaseRate: 7.05, CycleSec: 11, Region: "SGP-02", Protocol: "QUIC", Desc: "High-frequency liquidity node with tight settlement loops."},
	{CatalogID: "nft-forge", Name: "NFT.FORGE", Code: "MOD-07", Rarity: "epic", YieldType: "nft", Price: 520, BaseRate: 2.04, CycleSec: 20, Region: "TOK-01", Protocol: "IPFS/RPC", Desc: "Indexes metadata pools to synthesize rare NFT shards; shards settle to USDT 1:1."},
	{CatalogID: "lavx-core", Name: "LAVX.CORE", Code: "MOD-08", Rarity: "epic", YieldType: "lavx", Price: 580, BaseRate: 7.95, CycleSec: 13, Region: "ZRH-02", Protocol: "gRPC", Desc: "Multi-threaded validator core producing sustained LAVX."},
	{CatalogID: "vch-vault", Name: "VCH.VAULT", Code: "MOD-09", Rarity: "mythic", YieldType: "voucher", Price: 920, BaseRate: 4.32, CycleSec: 16, Region: "GVA-01", Protocol: "MPC/TLS", Desc: "Private signing vault outputting medium & heavy voucher keys; vouchers settle to USDT 1:1."},
	{CatalogID: "cash-obsidian", Name: "OBSIDIAN.$", Code: "MOD-10", Rarity: "mythic", YieldType: "usdt", Price: 1150, BaseRate: 19.20, CycleSec: 9, Region: "FRA-09", Protocol: "QUIC/H3", Desc: "Institutional dark-pool engine with accelerated payouts."},
	{CatalogID: "nft-apex", Name: "APEX.NFT", Code: "MOD-11", Rarity: "legendary", YieldType: "nft", Price: 1680, BaseRate: 8.70, CycleSec: 14, Region: "HEL-01", Protocol: "ZK-RPC", Desc: "Zero-knowledge collector cluster forging Mythic shard runs; shards settle to USDT 1:1."},
	{CatalogID: "xavero-root", Name: "ROOT.LAVX", Code: "MOD-12", Rarity: "legendary", YieldType: "lavx", Price: 2100, BaseRate: 29.40, CycleSec: 8, Region: "CORE-00", Protocol: "MESH/V3", Desc: "Flagship genesis node wired directly into the Xavero spine."},
}

var PluginCatalog = []PluginSpec{
	{PluginID: "amp-5", Name: "Yield Amp v1", Short: "+5%", Tag: "AMP", Rarity: "common", Price: 65, BonusPct: 5, FallbackPct: 5, AppliesTo: nil, Desc: "Boosts attached node output by +5%."},
	{PluginID: "amp-12", Name: "Yield Amp v2", Short: "+12%", Tag: "AMP", Rarity: "rare", Price: 145, BonusPct: 12, FallbackPct: 12, AppliesTo: nil, Desc: "Tuned kernel patch delivering +12% output."},
	{PluginID: "cash-router", Name: "Alpha $ Router", Short: "+18% $", Tag: "FX", Rarity: "rare", Price: 160, BonusPct: 18, FallbackPct: 4, AppliesTo: []string{"usdt", "stock"}, Desc: "+18% on USDT & Stock nodes (+4% on others)."},
	{PluginID: "lavx-bridge", Name: "LAVX Overdrive", Short: "+20% LX", Tag: "LX", Rarity: "epic", Price: 240, BonusPct: 20, FallbackPct: 5, AppliesTo: []string{"lavx"}, Desc: "+20% output on LAVX nodes (+5% on others)."},
	{PluginID: "shard-lens", Name: "Shard Harvester", Short: "+22% SHD", Tag: "NFT", Rarity: "epic", Price: 255, BonusPct: 22, FallbackPct: 5, AppliesTo: []string{"nft"}, Desc: "+22% output on NFT Shard nodes (+5% on others)."},
	{PluginID: "vch-proxy", Name: "Voucher Proxy", Short: "+20% VCH", Tag: "VCH", Rarity: "epic", Price: 225, BonusPct: 20, FallbackPct: 5, AppliesTo: []string{"voucher"}, Desc: "+20% output on Voucher nodes (+5% on others)."},
	{PluginID: "cold-cache", Name: "Cold Cache", Short: "+15%", Tag: "MEM", Rarity: "mythic", Price: 340, BonusPct: 15, FallbackPct: 15, AppliesTo: nil, Desc: "Zero-jitter cache buffer: +15% universal output."},
	{PluginID: "quantum-bus", Name: "Quantum Bus", Short: "+28%", Tag: "QNT", Rarity: "legendary", Price: 620, BonusPct: 28, FallbackPct: 28, AppliesTo: nil, Desc: "Flagship interconnect bus: +28% on any module."},
}

func FindModule(catalogID string) (ModuleSpec, bool) {
	for _, m := range ModuleCatalog {
		if m.CatalogID == catalogID {
			return m, true
		}
	}
	return ModuleSpec{}, false
}

func FindPlugin(pluginID string) (PluginSpec, bool) {
	for _, p := range PluginCatalog {
		if p.PluginID == pluginID {
			return p, true
		}
	}
	return PluginSpec{}, false
}

func PluginBonusPct(pluginID, yieldType string) (float64, bool) {
	pl, ok := FindPlugin(pluginID)
	if !ok {
		return 0, false
	}
	if len(pl.AppliesTo) == 0 {
		return pl.BonusPct, true
	}
	for _, t := range pl.AppliesTo {
		if t == yieldType {
			return pl.BonusPct, true
		}
	}
	return pl.FallbackPct, false
}

func ComputeEffectiveRate(catalogID string, plugins []string) float64 {
	m, ok := FindModule(catalogID)
	if !ok {
		return 0
	}
	bonus := 0.0
	for _, pid := range plugins {
		pct, _ := PluginBonusPct(pid, m.YieldType)
		bonus += pct
	}
	return m.BaseRate * (1.0 + bonus/100.0)
}
