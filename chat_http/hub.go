package chat_http

import (
	"encoding/json"
	"sync"
)

type Hub struct {
	mu       sync.RWMutex
	conns    map[int]map[chan []byte]struct{}
	playerID map[int]string
}

func NewHub() *Hub {
	return &Hub{
		conns:    make(map[int]map[chan []byte]struct{}),
		playerID: make(map[int]string),
	}
}

func (h *Hub) Subscribe(userID int, playerID string) (chan []byte, func()) {
	ch := make(chan []byte, 32)
	h.mu.Lock()
	wasOnline := len(h.conns[userID]) > 0
	if h.conns[userID] == nil {
		h.conns[userID] = make(map[chan []byte]struct{})
	}
	h.conns[userID][ch] = struct{}{}
	h.playerID[userID] = playerID
	h.mu.Unlock()
	if !wasOnline && playerID != "" {
		h.broadcastPresence(playerID, true)
	}

	return ch, func() {
		wentOffline := false
		h.mu.Lock()
		if set := h.conns[userID]; set != nil {
			delete(set, ch)
			if len(set) == 0 {
				delete(h.conns, userID)
				wentOffline = true
			}
		}
		h.mu.Unlock()
		if wentOffline && playerID != "" {
			h.broadcastPresence(playerID, false)
		}
	}
}

func (h *Hub) Publish(userID int, eventType string, data any) {
	payload, err := json.Marshal(map[string]any{
		"type": eventType,
		"data": data,
	})
	if err != nil {
		return
	}
	h.mu.RLock()
	set := h.conns[userID]
	for ch := range set {
		select {
		case ch <- payload:
		default:
		}
	}
	h.mu.RUnlock()
}

func (h *Hub) broadcastPresence(playerID string, online bool) {
	payload, err := json.Marshal(map[string]any{
		"type": "presence",
		"data": map[string]any{"playerId": playerID, "online": online},
	})
	if err != nil {
		return
	}
	h.mu.RLock()
	for _, set := range h.conns {
		for ch := range set {
			select {
			case ch <- payload:
			default:
			}
		}
	}
	h.mu.RUnlock()
}

func (h *Hub) IsOnline(playerID string) bool {
	if playerID == "" {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for userID := range h.conns {
		if h.playerID[userID] == playerID {
			return true
		}
	}
	return false
}
