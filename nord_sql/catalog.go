package nord_sql

// NORD component catalog.
//
// All prices are in Xavero dollars and calibrated against the existing game
// modules (Mining servers cost $30..$1500 and earn $0.7..$33/h, Battle Pass
// cash rewards run $5..$2000). NORD is a long-term engineering sink: a
// complete high-end build costs a few thousand dollars and earns a comparable
// hourly rate, but never "exhausts" like Mining servers do.

type Category string

const (
	CatBoard      Category = "board"
	CatCPU        Category = "cpu"
	CatChip       Category = "chip"
	CatRAM        Category = "ram"
	CatStorage    Category = "storage"
	CatPSU        Category = "psu"
	CatCooling    Category = "cooling"
	CatController Category = "controller"
	CatAddon      Category = "addon"
	CatModule     Category = "module"
	CatCable      Category = "cable"
	CatConnector  Category = "connector"
)

// SlotFamily is the physical socket family a category plugs into.
func (c Category) SlotFamily() string {
	switch c {
	case CatBoard:
		return "board"
	case CatCPU, CatChip:
		return "compute"
	case CatRAM:
		return "memory"
	case CatStorage:
		return "storage"
	case CatPSU:
		return "power"
	case CatCooling:
		return "cooling"
	case CatController:
		return "controller"
	case CatAddon, CatModule:
		return "addon"
	case CatConnector:
		return "module"
	}
	return ""
}

// NeedsData reports whether a component must be connected to the data bus.
func (c Category) NeedsData() bool {
	switch c {
	case CatCPU, CatChip, CatRAM, CatStorage, CatController, CatAddon, CatModule, CatConnector:
		return true
	}
	return false
}

type Rarity string

const (
	RarityCommon    Rarity = "common"
	RarityUncommon  Rarity = "uncommon"
	RarityRare      Rarity = "rare"
	RarityEpic      Rarity = "epic"
	RarityLegendary Rarity = "legendary"
	RarityMythic    Rarity = "mythic"
)

// Stats is the full engineering profile of a part.
type Stats struct {
	Compute    float64 `json:"compute"`
	Memory     float64 `json:"memory"`
	Bandwidth  float64 `json:"bandwidth"`
	Efficiency float64 `json:"efficiency"` // multiplier, 1.0 = neutral
	Heat       float64 `json:"heat"`
	Watts      float64 `json:"watts"`
	Stability  float64 `json:"stability"`
	Capacity   float64 `json:"capacity"` // PSU watts or cooling heat capacity
	PowerPorts int     `json:"powerPorts"`
	DataPorts  int     `json:"dataPorts"`
	CoolPorts  int     `json:"coolPorts"`
	Quality    float64 `json:"quality"` // cable grade 0..1, connector bonus
}

type ComponentDef struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Manufacturer string   `json:"manufacturer"`
	Generation   string   `json:"generation"`
	Category     Category `json:"category"`
	Rarity       Rarity   `json:"rarity"`
	Price        float64  `json:"price"`
	Description  string   `json:"description"`
	SlotFamily   string   `json:"slotFamily"`
	Stats
}

func c(id, name, man, gen string, cat Category, rar Rarity, price float64, desc string, st Stats) ComponentDef {
	if st.Efficiency == 0 {
		st.Efficiency = 1
	}
	return ComponentDef{
		ID: id, Name: name, Manufacturer: man, Generation: gen,
		Category: cat, Rarity: rar, Price: price, Description: desc,
		SlotFamily: cat.SlotFamily(), Stats: st,
	}
}

// NordCatalog is intentionally data-driven: add a line and it appears in the
// shop, the guide and the 3D overlay automatically.
var NordCatalog = []ComponentDef{
	// ---------------- MOTHERBOARDS ----------------
	c("brd-k1", "Kestrel K1 Backplane", "Kestrel", "G1", CatBoard, RarityCommon, 18, "Entry backplane. Four data lanes, enough for a first build.", Stats{DataPorts: 4, Heat: 3, Stability: 2}),
	c("brd-v2", "Vantablack V2 Bus", "Vantablack", "G1", CatBoard, RarityUncommon, 40, "Five data lanes and cleaner signal paths.", Stats{DataPorts: 5, Heat: 4, Stability: 4}),
	c("brd-m2", "Meridian M2 Fabric", "Meridian", "G2", CatBoard, RarityRare, 85, "Six lanes. Built for multi-chip layouts.", Stats{DataPorts: 6, Heat: 6, Stability: 6}),
	c("brd-h3", "Halcyon H3 Mesh", "Halcyon", "G2", CatBoard, RarityEpic, 170, "Seven lanes with shielded traces.", Stats{DataPorts: 7, Heat: 8, Stability: 8}),
	c("brd-t4", "Torus T4 Lattice", "Torus", "G3", CatBoard, RarityEpic, 340, "Eight lanes. Handles dense compute clusters.", Stats{DataPorts: 8, Heat: 10, Stability: 10}),
	c("brd-s5", "Sable S5 Substrate", "Sable", "G3", CatBoard, RarityLegendary, 650, "Ten lanes, low impedance, laboratory grade.", Stats{DataPorts: 10, Heat: 14, Stability: 14}),

	// ---------------- CPUS ----------------
	c("cpu-k1", "Kestrel K1 Core", "Kestrel", "G1", CatCPU, RarityCommon, 24, "Entry dual-core compute module.", Stats{Compute: 40, Bandwidth: 10, Watts: 15, Heat: 8, Efficiency: 1.0}),
	c("cpu-v2", "Vantablack V2 Core", "Vantablack", "G1", CatCPU, RarityUncommon, 55, "Higher clocks, slightly warmer.", Stats{Compute: 85, Bandwidth: 20, Watts: 30, Heat: 15, Efficiency: 1.02}),
	c("cpu-m2", "Meridian M2 Core", "Meridian", "G2", CatCPU, RarityRare, 120, "Balanced compute with a stable power curve.", Stats{Compute: 160, Bandwidth: 34, Watts: 52, Heat: 26, Efficiency: 1.05, Stability: 2}),
	c("cpu-h3", "Halcyon H3 Core", "Halcyon", "G2", CatCPU, RarityEpic, 240, "Four clusters on one die.", Stats{Compute: 280, Bandwidth: 56, Watts: 80, Heat: 40, Efficiency: 1.08, Stability: 4}),
	c("cpu-t4", "Torus T4 Core", "Torus", "G3", CatCPU, RarityEpic, 420, "Wide vector unit for heavy workloads.", Stats{Compute: 460, Bandwidth: 84, Watts: 120, Heat: 62, Efficiency: 1.10, Stability: 5}),
	c("cpu-s4", "Sable S4 Core", "Sable", "G3", CatCPU, RarityLegendary, 760, "Binned silicon, exceptional efficiency.", Stats{Compute: 720, Bandwidth: 120, Watts: 165, Heat: 88, Efficiency: 1.14, Stability: 7}),
	c("cpu-n5", "Noric N5 Core", "Noric", "G4", CatCPU, RarityLegendary, 1200, "Next-generation compute engine.", Stats{Compute: 1050, Bandwidth: 165, Watts: 220, Heat: 118, Efficiency: 1.18, Stability: 9}),
	c("cpu-h5", "Halcyon H5 Aurora", "Halcyon", "G4", CatCPU, RarityMythic, 2200, "Flagship chip. The heart of a serious machine.", Stats{Compute: 1600, Bandwidth: 240, Watts: 300, Heat: 150, Efficiency: 1.22, Stability: 12}),

	// ---------------- COMPUTE CHIPS ----------------
	c("chip-k1", "Kestrel Assist Chip", "Kestrel", "G1", CatChip, RarityCommon, 8, "Tiny co-processor for light tasks.", Stats{Compute: 12, Bandwidth: 4, Watts: 4, Heat: 2}),
	c("chip-v2", "Vantablack Vector Chip", "Vantablack", "G1", CatChip, RarityUncommon, 20, "Vector math offload.", Stats{Compute: 28, Bandwidth: 8, Watts: 8, Heat: 4}),
	c("chip-m2", "Meridian Crypto Chip", "Meridian", "G2", CatChip, RarityRare, 45, "Hashing accelerator. Warm under load.", Stats{Compute: 55, Bandwidth: 15, Watts: 14, Heat: 8, Efficiency: 1.03}),
	c("chip-h3", "Halcyon Tensor Chip", "Halcyon", "G2", CatChip, RarityEpic, 95, "Tensor operations at low latency.", Stats{Compute: 100, Bandwidth: 24, Watts: 22, Heat: 13, Efficiency: 1.05}),
	c("chip-t4", "Torus Cache Chip", "Torus", "G3", CatChip, RarityEpic, 190, "Large on-die cache for data-heavy builds.", Stats{Compute: 180, Bandwidth: 40, Watts: 34, Heat: 20, Efficiency: 1.07}),
	c("chip-s5", "Sable Neural Chip", "Sable", "G3", CatChip, RarityLegendary, 360, "Neural accelerator with a silent profile.", Stats{Compute: 320, Bandwidth: 65, Watts: 55, Heat: 32, Efficiency: 1.12, Stability: 3}),

	// ---------------- MEMORY ----------------
	c("ram-k1", "Kestrel DDR Module", "Kestrel", "G1", CatRAM, RarityCommon, 12, "Single memory stick.", Stats{Memory: 16, Bandwidth: 6, Watts: 5, Heat: 2}),
	c("ram-v2", "Vantablack Low-Latency", "Vantablack", "G1", CatRAM, RarityUncommon, 28, "Tighter timings.", Stats{Memory: 40, Bandwidth: 12, Watts: 8, Heat: 4}),
	c("ram-m2", "Meridian ECC Module", "Meridian", "G2", CatRAM, RarityRare, 60, "Error-correcting memory for stable runs.", Stats{Memory: 90, Bandwidth: 24, Watts: 14, Heat: 7, Stability: 2}),
	c("ram-h3", "Halcyon Wide Buffer", "Halcyon", "G2", CatRAM, RarityEpic, 130, "Wide buffers, high sustained bandwidth.", Stats{Memory: 180, Bandwidth: 44, Watts: 22, Heat: 12, Stability: 3}),
	c("ram-t4", "Torus Stack Module", "Torus", "G3", CatRAM, RarityEpic, 260, "Stacked dies with a short trace path.", Stats{Memory: 340, Bandwidth: 76, Watts: 34, Heat: 18, Stability: 4}),
	c("ram-s5", "Sable Cache Module", "Sable", "G3", CatRAM, RarityLegendary, 520, "Massive memory with a cool profile.", Stats{Memory: 620, Bandwidth: 130, Watts: 52, Heat: 28, Efficiency: 1.06, Stability: 6}),

	// ---------------- STORAGE ----------------
	c("sto-k1", "Kestrel NV Storage", "Kestrel", "G1", CatStorage, RarityCommon, 10, "Fast boot drive.", Stats{Bandwidth: 8, Watts: 4, Heat: 1, Stability: 1}),
	c("sto-v2", "Vantablack Cache Drive", "Vantablack", "G1", CatStorage, RarityUncommon, 24, "Write cache for busy builds.", Stats{Bandwidth: 18, Watts: 6, Heat: 2, Stability: 2}),
	c("sto-m2", "Meridian Array", "Meridian", "G2", CatStorage, RarityRare, 50, "Striped array with parity.", Stats{Bandwidth: 36, Watts: 10, Heat: 3, Stability: 3}),
	c("sto-h3", "Halcyon Vault", "Halcyon", "G2", CatStorage, RarityEpic, 110, "High-throughput storage vault.", Stats{Bandwidth: 70, Watts: 16, Heat: 5, Stability: 4}),
	c("sto-t4", "Torus Memory Pool", "Torus", "G3", CatStorage, RarityEpic, 220, "Pooled flash for heavy swap loads.", Stats{Bandwidth: 130, Watts: 24, Heat: 8, Stability: 5}),
	c("sto-s5", "Sable Cold Store", "Sable", "G3", CatStorage, RarityLegendary, 440, "Large, quiet, extremely durable.", Stats{Bandwidth: 240, Watts: 36, Heat: 12, Stability: 7}),

	// ---------------- POWER SUPPLIES ----------------
	c("psu-k1", "Kestrel 150W", "Kestrel", "G1", CatPSU, RarityCommon, 14, "Compact entry PSU with three power leads.", Stats{Capacity: 150, PowerPorts: 3, Heat: 2}),
	c("psu-v2", "Vantablack 300W", "Vantablack", "G1", CatPSU, RarityUncommon, 32, "Four power leads.", Stats{Capacity: 300, PowerPorts: 4, Heat: 3}),
	c("psu-m2", "Meridian 600W", "Meridian", "G2", CatPSU, RarityRare, 70, "Five power leads, stable rails.", Stats{Capacity: 600, PowerPorts: 5, Heat: 4, Stability: 1}),
	c("psu-h3", "Halcyon 1100W", "Halcyon", "G2", CatPSU, RarityEpic, 150, "Six power leads for dense builds.", Stats{Capacity: 1100, PowerPorts: 6, Heat: 6, Stability: 2}),
	c("psu-t4", "Torus 2000W", "Torus", "G3", CatPSU, RarityEpic, 300, "Eight power leads, low ripple.", Stats{Capacity: 2000, PowerPorts: 8, Heat: 8, Stability: 3}),
	c("psu-s5", "Sable 3600W", "Sable", "G3", CatPSU, RarityLegendary, 600, "Ten power leads. Room for anything.", Stats{Capacity: 3600, PowerPorts: 10, Heat: 10, Stability: 5}),

	// ---------------- COOLING ----------------
	c("cool-k1", "Kestrel Air Heatsink", "Kestrel", "G1", CatCooling, RarityCommon, 10, "Small passive heatsink with a low-speed fan.", Stats{Capacity: 25, Watts: 5, CoolPorts: 1}),
	c("cool-v2", "Vantablack Tower Cooler", "Vantablack", "G1", CatCooling, RarityUncommon, 24, "Taller fins, more surface area.", Stats{Capacity: 55, Watts: 8, CoolPorts: 1}),
	c("cool-m2", "Meridian Loop", "Meridian", "G2", CatCooling, RarityRare, 52, "Sealed liquid loop.", Stats{Capacity: 110, Watts: 12, CoolPorts: 2, Stability: 1}),
	c("cool-h3", "Halcyon Radiator", "Halcyon", "G2", CatCooling, RarityEpic, 110, "Large radiator with quiet fans.", Stats{Capacity: 220, Watts: 18, CoolPorts: 2, Stability: 2}),
	c("cool-t4", "Torus Chiller", "Torus", "G3", CatCooling, RarityEpic, 220, "Active chiller for overclocked builds.", Stats{Capacity: 400, Watts: 26, CoolPorts: 2, Stability: 3}),
	c("cool-s5", "Sable Cryo Plate", "Sable", "G3", CatCooling, RarityLegendary, 440, "Cryo plate. Near-silent, extremely effective.", Stats{Capacity: 700, Watts: 36, CoolPorts: 3, Stability: 5}),

	// ---------------- CONTROLLERS ----------------
	c("ctl-k1", "Kestrel Bus Controller", "Kestrel", "G1", CatController, RarityCommon, 16, "Basic bus arbitration.", Stats{Stability: 3, DataPorts: 1, Watts: 3, Heat: 2}),
	c("ctl-v2", "Vantablack Signal Controller", "Vantablack", "G1", CatController, RarityUncommon, 36, "Cleaner signals, fewer retries.", Stats{Stability: 5, DataPorts: 1, Watts: 5, Heat: 3}),
	c("ctl-m2", "Meridian Fabric Controller", "Meridian", "G2", CatController, RarityRare, 80, "Two extra data lanes.", Stats{Stability: 7, DataPorts: 2, Watts: 7, Heat: 4}),
	c("ctl-h3", "Halcyon Power Controller", "Halcyon", "G2", CatController, RarityEpic, 160, "Smooths power delivery under load.", Stats{Stability: 9, DataPorts: 2, PowerPorts: 1, Watts: 9, Heat: 6}),
	c("ctl-t4", "Torus Cluster Controller", "Torus", "G3", CatController, RarityLegendary, 320, "Coordinates many compute nodes.", Stats{Stability: 12, DataPorts: 3, Watts: 12, Heat: 8, Efficiency: 1.04}),

	// ---------------- ADD-ONS ----------------
	c("add-k1", "Kestrel Extra Lane", "Kestrel", "G1", CatAddon, RarityCommon, 22, "Adds one data lane.", Stats{DataPorts: 1, Watts: 4, Heat: 2}),
	c("add-v2", "Vantablack Power Tap", "Vantablack", "G1", CatAddon, RarityUncommon, 48, "Adds one power lead.", Stats{PowerPorts: 1, Watts: 4, Heat: 3}),
	c("add-m2", "Meridian Buffer Board", "Meridian", "G2", CatAddon, RarityRare, 96, "Extra memory and a data lane.", Stats{Memory: 48, DataPorts: 1, Watts: 10, Heat: 5}),
	c("add-h3", "Halcyon Compute Card", "Halcyon", "G2", CatAddon, RarityEpic, 190, "Secondary compute card.", Stats{Compute: 140, Bandwidth: 28, DataPorts: 1, Watts: 40, Heat: 22, Efficiency: 1.03}),
	c("add-t4", "Torus Cool Bridge", "Torus", "G3", CatAddon, RarityEpic, 260, "Moves heat away from the core.", Stats{Capacity: 80, CoolPorts: 1, Watts: 8, Heat: 0, Stability: 3}),
	c("add-s5", "Sable Power Stage", "Sable", "G3", CatAddon, RarityLegendary, 520, "Adds power headroom and stability.", Stats{PowerPorts: 2, Stability: 6, Watts: 6, Heat: 4}),

	// ---------------- MODULES / CONNECTORS ----------------
	c("mod-k1", "Kestrel Contact Set", "Kestrel", "G1", CatConnector, RarityCommon, 12, "Gold-plated contacts. Better cable seating.", Stats{Quality: 0.03, Watts: 1, Heat: 1}),
	c("mod-v2", "Vantablack Shielded Pair", "Vantablack", "G1", CatConnector, RarityUncommon, 28, "Shielded connectors reduce noise.", Stats{Quality: 0.06, Stability: 2, Watts: 1, Heat: 1}),
	c("mod-m2", "Meridian Terminal Block", "Meridian", "G2", CatConnector, RarityRare, 64, "Industrial terminal block.", Stats{Quality: 0.1, Stability: 3, PowerPorts: 1, Watts: 1, Heat: 2}),
	c("mod-h3", "Halcyon Precision Socket", "Halcyon", "G2", CatConnector, RarityEpic, 140, "Precision socket with low resistance.", Stats{Quality: 0.16, Stability: 5, DataPorts: 1, Watts: 1, Heat: 2}),
	c("mod-t4", "Torus Superconductor Link", "Torus", "G3", CatConnector, RarityLegendary, 300, "Superconducting link. Almost no loss.", Stats{Quality: 0.24, Stability: 7, Watts: 0, Heat: 1}),

	// ---------------- CABLES ----------------
	c("cab-k1", "Kestrel Basic Cable", "Kestrel", "G1", CatCable, RarityCommon, 6, "Short unshielded cable.", Stats{Quality: 0.55}),
	c("cab-v2", "Vantablack Shielded Cable", "Vantablack", "G1", CatCable, RarityUncommon, 14, "Shielded twisted pair.", Stats{Quality: 0.65}),
	c("cab-m2", "Meridian Braided Cable", "Meridian", "G2", CatCable, RarityRare, 30, "Braided, low-loss cable.", Stats{Quality: 0.75}),
	c("cab-h3", "Halcyon Oxygen-Free Cable", "Halcyon", "G2", CatCable, RarityEpic, 60, "Oxygen-free copper.", Stats{Quality: 0.85}),
	c("cab-t4", "Torus Cryo Cable", "Torus", "G3", CatCable, RarityEpic, 120, "Cryo-treated conductors.", Stats{Quality: 0.93}),
	c("cab-s5", "Sable Perfect Link", "Sable", "G3", CatCable, RarityLegendary, 240, "Laboratory-grade link. Maximum signal integrity.", Stats{Quality: 0.99}),
}

var catalogIndex = func() map[string]ComponentDef {
	m := make(map[string]ComponentDef, len(NordCatalog))
	for _, def := range NordCatalog {
		m[def.ID] = def
	}
	return m
}()

func GetComponent(id string) (ComponentDef, bool) {
	def, ok := catalogIndex[id]
	return def, ok
}

// BestCableQuality returns the highest cable grade the player owns.
func BestCableQuality(owned map[string]int) float64 {
	best := 0.0
	for id, qty := range owned {
		if qty <= 0 {
			continue
		}
		if def, ok := GetComponent(id); ok && def.Category == CatCable && def.Quality > best {
			best = def.Quality
		}
	}
	return best
}
