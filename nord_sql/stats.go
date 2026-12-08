package nord_sql

import (
	"fmt"
	"math"
)

// Economy constants. 1 NORD exchanges for 0.10 USD with a 5% fee; a healthy
// high-end build therefore earns roughly $20..$30/h, in line with the top
// Mining servers, while an entry build earns about $0.6/h like an entry
// Mining server.
const (
	NordToUsdRate   = 0.10
	NordExchangeFee = 0.05
	NordMinExchange = 10.0
	NordMaintenance = 0.10 // share of gross income spent on upkeep
)

type WireRow struct {
	ID      int64
	From    string
	To      string
	Kind    string
	Quality float64
}

type BuildStats struct {
	Compute    float64 `json:"compute"`
	Memory     float64 `json:"memory"`
	Bandwidth  float64 `json:"bandwidth"`
	PowerDraw  float64 `json:"powerDraw"`
	PsuCapacity float64 `json:"psuCapacity"`
	PowerRatio float64 `json:"powerRatio"`
	Heat       float64 `json:"heat"`
	Cooling    float64 `json:"cooling"`
	Temperature float64 `json:"temperature"`
	Stability  float64 `json:"stability"`
	Efficiency float64 `json:"efficiency"`
	WiringQuality float64 `json:"wiringQuality"`

	GrossPerHour       float64 `json:"grossPerHour"`
	MaintenancePerHour float64 `json:"maintenancePerHour"`
	NetPerHour         float64 `json:"netPerHour"`
	NetUsdPerHour      float64 `json:"netUsdPerHour"`

	InstalledCount int `json:"installedCount"`
	OnlineCount    int `json:"onlineCount"`
	PowerWires     int `json:"powerWires"`
	DataWires      int `json:"dataWires"`
	CoolWires      int `json:"coolWires"`
	MissingPower   int `json:"missingPower"`
	MissingData    int `json:"missingData"`

	Throttled bool     `json:"throttled"`
	Status    string   `json:"status"`
	Issues    []string `json:"issues"`
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ComputeBuildStats is the single authoritative engineering model. The
// frontend mirrors this formula for live previews, so keep both in sync.
func ComputeBuildStats(installed map[string]ComponentDef, wires []WireRow) BuildStats {
	var s BuildStats
	s.InstalledCount = len(installed)
	s.Issues = []string{}

	board, hasBoard := installed["board.main"]
	_, hasPSU := installed["power.0"]

	connected := map[string]bool{}
	qualitySum := 0.0
	for _, w := range wires {
		connected[w.From] = true
		connected[w.To] = true
		qualitySum += w.Quality
		switch w.Kind {
		case PortPower:
			s.PowerWires++
		case PortData:
			s.DataWires++
		case PortCool:
			s.CoolWires++
		}
	}
	if len(wires) > 0 {
		s.WiringQuality = qualitySum / float64(len(wires))
	}

	var powerDemand, psuCapacity, heat, cooling, stabilitySum float64
	var compute, memory, bandwidth, onlineCompute float64

	for slotID, def := range installed {
		needsPower := def.Watts > 0
		needsData := def.Category.NeedsData() && def.Category != CatBoard
		powered := !needsPower || connected[ComponentPort(slotID, PortPower)]
		dataOK := !needsData || connected[ComponentPort(slotID, PortData)]
		online := powered && dataOK

		if !powered {
			s.MissingPower++
		}
		if !dataOK {
			s.MissingData++
		}

		if def.Capacity > 0 {
			if def.Category == CatPSU {
				psuCapacity += def.Capacity // the PSU is the source, it needs no feed
			} else if powered {
				cooling += def.Capacity
				if connected[ComponentPort(slotID, PortCool)] {
					cooling += def.Capacity * 0.08
				}
			}
		}
		if powered {
			powerDemand += def.Watts
		}
		if !online {
			continue
		}
		s.OnlineCount++
		stabilitySum += def.Stability
		onlineCompute += def.Compute
		heat += def.Heat
		compute += def.Compute * def.Efficiency
		memory += def.Memory * def.Efficiency
		bandwidth += def.Bandwidth * def.Efficiency
	}

	s.PowerDraw = powerDemand
	s.PsuCapacity = psuCapacity
	if psuCapacity > 0 {
		s.PowerRatio = clamp(psuCapacity/math.Max(powerDemand, 1), 0, 1)
	}
	if s.PowerRatio == 0 && powerDemand == 0 && psuCapacity > 0 {
		s.PowerRatio = 1
	}

	// Same-manufacturer and same-generation parts work better together.
	synergy := 1.0
	if hasBoard {
		for _, def := range installed {
			if def.Compute <= 0 {
				continue
			}
			if def.Manufacturer == board.Manufacturer {
				synergy += 0.04
			}
			if def.Generation == board.Generation {
				synergy += 0.02
			}
		}
	}

	load := 0.65 + 0.35*s.PowerRatio
	s.Heat = heat * load
	s.Cooling = cooling
	s.Temperature = clamp(32+math.Max(0, s.Heat-s.Cooling)*0.55, 22, 120)

	thermalFactor := 1.0
	switch {
	case s.Temperature > 95:
		thermalFactor = 0
	case s.Temperature > 85:
		thermalFactor = 0.45
	case s.Temperature > 75:
		thermalFactor = 0.7
	case s.Temperature > 65:
		thermalFactor = 0.9
	}

	compute *= s.PowerRatio * thermalFactor * synergy
	memory *= s.PowerRatio
	bandwidth *= s.PowerRatio * thermalFactor

	s.Compute = compute
	s.Memory = memory
	s.Bandwidth = bandwidth

	utilization := 0.0
	if s.InstalledCount > 0 {
		utilization = float64(s.OnlineCount) / float64(s.InstalledCount)
	}
	thermalScore := clamp(100-math.Max(0, s.Temperature-45)*1.4, 0, 100)
	powerScore := s.PowerRatio * 100
	wiringScore := s.WiringQuality * 100

	stability := 60 + stabilitySum + s.WiringQuality*20 -
		(1-s.PowerRatio)*30 - math.Max(0, s.Temperature-70)*0.8 -
		float64(s.MissingPower+s.MissingData)*3
	if !hasBoard {
		stability -= 20
	}
	if !hasPSU {
		stability -= 20
	}
	s.Stability = clamp(stability, 0, 100)

	s.Efficiency = 0.30*(utilization*100) + 0.25*thermalScore + 0.20*powerScore + 0.25*wiringScore
	if !hasBoard {
		s.Efficiency *= 0.2
	}
	s.Efficiency = clamp(s.Efficiency, 0, 100)

	if hasBoard && compute > 0 {
		s.GrossPerHour = (0.4 + compute*0.15 + bandwidth*0.02) * (0.35 + s.Efficiency/100*0.95)
	}
	s.MaintenancePerHour = s.GrossPerHour*NordMaintenance + float64(s.InstalledCount)*0.02
	s.NetPerHour = math.Max(0, s.GrossPerHour-s.MaintenancePerHour)
	s.NetUsdPerHour = s.NetPerHour * NordToUsdRate

	// Diagnostics, consumed by the guide and the status pill.
	switch {
	case s.InstalledCount == 0:
		s.Status = "empty"
		s.Issues = append(s.Issues, "Шасси пустое. Сначала установите материнскую плату.")
	case !hasBoard:
		s.Status = "offline"
		s.Issues = append(s.Issues, "Материнская плата не установлена.")
	case !hasPSU:
		s.Status = "offline"
		s.Issues = append(s.Issues, "Блок питания не установлен.")
	case onlineCompute <= 0:
		s.Status = "idle"
		s.Issues = append(s.Issues, "Нет работающего вычислителя. Установите процессор и подключите кабели.")
	case s.Temperature > 95:
		s.Status = "critical"
		s.Issues = append(s.Issues, "Критическая температура. Добавьте охлаждение или снизьте нагрузку.")
	case s.PowerRatio < 0.5:
		s.Status = "critical"
		s.Issues = append(s.Issues, "Блок питания сильно перегружен.")
	case s.Temperature > 80:
		s.Status = "throttled"
		s.Issues = append(s.Issues, "Перегрев снижает производительность.")
	case s.PowerRatio < 0.9:
		s.Status = "throttled"
		s.Issues = append(s.Issues, "Блок питания близок к пределу.")
	case s.Stability < 45:
		s.Status = "unstable"
		s.Issues = append(s.Issues, "Шина нестабильна. Проверьте кабели и заземление.")
	default:
		s.Status = "online"
	}
	if s.MissingPower > 0 {
		s.Issues = append(s.Issues, fmt.Sprintf("%d компонент(ов) без кабеля питания.", s.MissingPower))
	}
	if s.MissingData > 0 {
		s.Issues = append(s.Issues, fmt.Sprintf("%d компонент(ов) без кабеля данных.", s.MissingData))
	}
	if s.WiringQuality > 0 && s.WiringQuality < 0.6 {
		s.Issues = append(s.Issues, "Низкое качество кабелей. Кабели лучше повысят стабильность.")
	}

	// Round the public numbers for a clean JSON payload.
	s.Compute = round2(s.Compute)
	s.Memory = round2(s.Memory)
	s.Bandwidth = round2(s.Bandwidth)
	s.PowerDraw = round2(s.PowerDraw)
	s.PsuCapacity = round2(s.PsuCapacity)
	s.PowerRatio = round2(s.PowerRatio)
	s.Heat = round2(s.Heat)
	s.Cooling = round2(s.Cooling)
	s.Temperature = round2(s.Temperature)
	s.Stability = round2(s.Stability)
	s.Efficiency = round2(s.Efficiency)
	s.WiringQuality = round2(s.WiringQuality)
	s.GrossPerHour = round2(s.GrossPerHour)
	s.MaintenancePerHour = round2(s.MaintenancePerHour)
	s.NetPerHour = round2(s.NetPerHour)
	s.NetUsdPerHour = round2(s.NetUsdPerHour)
	return s
}
