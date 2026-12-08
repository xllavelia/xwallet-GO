package nord_sql

import (
	"fmt"
	"strconv"
	"strings"
)

// SlotDef describes one physical socket inside the NORD chassis.
// The IDs are shared with the 3D scene on the frontend: the same string
// identifies the socket in the database, the API and the mesh.
type SlotDef struct {
	ID     string `json:"id"`
	Family string `json:"family"`
	Label  string `json:"label"`
	Order  int    `json:"order"` // 1D position used for cable length penalties
}

var Slots = []SlotDef{
	{ID: "board.main", Family: "board", Label: "Материнская плата", Order: 8},
	{ID: "compute.0", Family: "compute", Label: "Вычислитель 0", Order: 4},
	{ID: "compute.1", Family: "compute", Label: "Вычислитель 1", Order: 5},
	{ID: "memory.0", Family: "memory", Label: "Память 0", Order: 6},
	{ID: "memory.1", Family: "memory", Label: "Память 1", Order: 7},
	{ID: "memory.2", Family: "memory", Label: "Память 2", Order: 9},
	{ID: "memory.3", Family: "memory", Label: "Память 3", Order: 10},
	{ID: "storage.0", Family: "storage", Label: "Накопитель 0", Order: 11},
	{ID: "storage.1", Family: "storage", Label: "Накопитель 1", Order: 12},
	{ID: "power.0", Family: "power", Label: "Отсек питания", Order: 13},
	{ID: "cooling.0", Family: "cooling", Label: "Охлаждение 0", Order: 2},
	{ID: "cooling.1", Family: "cooling", Label: "Охлаждение 1", Order: 3},
	{ID: "controller.0", Family: "controller", Label: "Контроллер", Order: 14},
	{ID: "addon.0", Family: "addon", Label: "Доп. плата 0", Order: 15},
	{ID: "addon.1", Family: "addon", Label: "Доп. плата 1", Order: 16},
	{ID: "module.0", Family: "module", Label: "Разъём", Order: 17},
}

var slotIndex = func() map[string]SlotDef {
	m := make(map[string]SlotDef, len(Slots))
	for _, s := range Slots {
		m[s.ID] = s
	}
	return m
}()

func GetSlot(id string) (SlotDef, bool) {
	s, ok := slotIndex[id]
	return s, ok
}

// Hub ports are virtual sockets on the backplane / PSU / cooling manifold.
const (
	PortPower = "pwr"
	PortData  = "data"
	PortCool  = "cool"
)

func ComponentPort(slotID, kind string) string { return slotID + ":" + kind }

func HubPort(kind string, index int) string { return fmt.Sprintf("hub:%s:%d", kind, index) }

// ParsePort returns (slotID or "hub", kind, index). Component ports have
// index -1; hub ports carry their index.
func ParsePort(port string) (scope, kind string, index int, ok bool) {
	parts := strings.Split(port, ":")
	if len(parts) < 2 {
		return "", "", -1, false
	}
	scope = parts[0]
	kind = parts[1]
	index = -1
	if scope == "hub" {
		if len(parts) != 3 {
			return "", "", -1, false
		}
		n, err := strconv.Atoi(parts[2])
		if err != nil {
			return "", "", -1, false
		}
		index = n
	} else if len(parts) != 2 {
		return "", "", -1, false
	}
	switch kind {
	case PortPower, PortData, PortCool:
		return scope, kind, index, true
	}
	return "", "", -1, false
}

// HubPorts is the number of sockets available for each port kind.
type HubPorts struct {
	Power int `json:"power"`
	Data  int `json:"data"`
	Cool  int `json:"cool"`
}

// HubPortsFor sums port capacity from every installed part.
func HubPortsFor(installed map[string]ComponentDef) HubPorts {
	var h HubPorts
	for _, def := range installed {
		h.Power += def.PowerPorts
		h.Data += def.DataPorts
		h.Cool += def.CoolPorts
	}
	return h
}

// ComponentPortKinds lists the ports a part exposes when installed.
func ComponentPortKinds(def ComponentDef) []string {
	var kinds []string
	if def.Watts > 0 {
		kinds = append(kinds, PortPower)
	}
	if def.Category.NeedsData() {
		kinds = append(kinds, PortData)
	}
	if def.Category == CatCooling && def.CoolPorts > 0 {
		kinds = append(kinds, PortCool)
	}
	return kinds
}
