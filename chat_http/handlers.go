package chat_http

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"xwallet-server/auth_http"
	"xwallet-server/bankcards_sql"
	"xwallet-server/battlepass_sql"
	"xwallet-server/chat_sql"
	"xwallet-server/checks_sql"
	"xwallet-server/transfer_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func ListHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		items, err := chat_sql.ListThreads(r.Context(), pool, userID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not load chats")
			return
		}
		for i := range items {
			items[i].Online = hub.IsOnline(items[i].PeerPlayerID)
		}
		prefs, _ := chat_sql.GetPrefs(r.Context(), pool, userID)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"items": items, "prefs": prefs})
	}
}

func MessagesHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		peerPlayerID := strings.TrimSpace(r.URL.Query().Get("peerId"))
		if peerPlayerID == "" {
			writeErr(w, http.StatusBadRequest, "peerId required")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, peerPlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "peer not found")
			return
		}
		messages, err := chat_sql.ListMessages(r.Context(), pool, userID, peer.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not load messages")
			return
		}
		hub.Publish(peer.ID, "read", map[string]any{"byPlayerId": user.PlayerID})
		mySettings, _ := chat_sql.GetPeerSettings(r.Context(), pool, userID, peer.ID)
		peerSettings, _ := chat_sql.GetPeerSettings(r.Context(), pool, peer.ID, userID)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"peer": map[string]any{
				"playerId":  peer.PlayerID,
				"username":  peer.Username,
				"avatarUrl": chat_sql.GetUserAvatar(r.Context(), pool, peer.ID),
				"isFriend":  chat_sql.PeerIsFriend(r.Context(), pool, userID, peer.ID),
				"online":    hub.IsOnline(peer.PlayerID),
			},
			"settings":      mySettings,
			"blockedByPeer": peerSettings.Blocked,
			"messages":      messages,
		})
	}
}

func SendHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ToPlayerID   string `json:"toPlayerId"`
			Body         string `json:"body"`
			ReplyToID    *int64 `json:"replyToId"`
			ReplyPreview string `json:"replyPreview"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		senderID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "sender not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, strings.TrimSpace(req.ToPlayerID))
		if err != nil {
			writeErr(w, http.StatusNotFound, "recipient not found")
			return
		}
		if senderID == peer.ID {
			writeErr(w, http.StatusBadRequest, "cannot message yourself")
			return
		}
		msg, err := chat_sql.InsertTextMessageWithReply(r.Context(), pool, senderID, peer.ID, user.PlayerID, peer.PlayerID, req.Body, req.ReplyToID, req.ReplyPreview)
		if err != nil {
			if errors.Is(err, chat_sql.ErrBlocked) {
				writeErr(w, http.StatusForbidden, "messaging is blocked")
				return
			}
			if errors.Is(err, chat_sql.ErrEmptyMessage) {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, "could not send message")
			return
		}
		hub.Publish(senderID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		hub.Publish(peer.ID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(msg)
	}
}

func RequestHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ToPlayerID string  `json:"toPlayerId"`
			Amount     float64 `json:"amount"`
			Note       string  `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		if err := bankcards_sql.ValidateCardAmount(req.Amount); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		senderID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "sender not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, strings.TrimSpace(req.ToPlayerID))
		if err != nil {
			writeErr(w, http.StatusNotFound, "recipient not found")
			return
		}
		if senderID == peer.ID {
			writeErr(w, http.StatusBadRequest, "cannot request from yourself")
			return
		}
		msg, err := chat_sql.InsertRequestMessage(r.Context(), pool, senderID, peer.ID, user.PlayerID, peer.PlayerID, req.Amount, req.Note)
		if err != nil {
			if errors.Is(err, chat_sql.ErrBlocked) {
				writeErr(w, http.StatusForbidden, "messaging is blocked")
				return
			}
			writeErr(w, http.StatusInternalServerError, "could not create request")
			return
		}
		hub.Publish(senderID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		hub.Publish(peer.ID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(msg)
	}
}

func PayRequestHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			MessageID int64 `json:"messageId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MessageID <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		payerID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		msg, requesterID, recipientID, err := chat_sql.GetRequestMessage(r.Context(), pool, req.MessageID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "request not found")
			return
		}
		if recipientID != payerID {
			writeErr(w, http.StatusForbidden, "not allowed to pay this request")
			return
		}
		if msg.ReqStatus != "pending" {
			writeErr(w, http.StatusConflict, "request already paid")
			return
		}
		transferID, _, err := transfer_sql.ExecuteTransfer(r.Context(), pool, payerID, requesterID, msg.TransferAmount, msg.Body)
		if err != nil {
			if errors.Is(err, transfer_sql.ErrInsufficientBalance) {
				writeErr(w, http.StatusPaymentRequired, "insufficient balance")
				return
			}
			writeErr(w, http.StatusInternalServerError, "payment failed")
			return
		}
		refCode := fmt.Sprintf("INV-%d", transferID)
		if detail, dErr := transfer_sql.GetTransferDetail(r.Context(), pool, transferID, payerID); dErr == nil && detail.ReferenceCode != "" {
			refCode = detail.ReferenceCode
		}
		_ = chat_sql.MarkRequestPaid(r.Context(), pool, req.MessageID, transferID, refCode)
		payload := map[string]any{"messageId": req.MessageID, "reqStatus": "paid", "transferRef": refCode}
		hub.Publish(requesterID, "msg_update", payload)
		hub.Publish(payerID, "msg_update", payload)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(payload)
	}
}

func SendCheckHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ToPlayerID string  `json:"toPlayerId"`
			Amount     float64 `json:"amount"`
			Note       string  `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		senderID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "sender not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, strings.TrimSpace(req.ToPlayerID))
		if err != nil {
			writeErr(w, http.StatusNotFound, "recipient not found")
			return
		}
		if senderID == peer.ID {
			writeErr(w, http.StatusBadRequest, "cannot send check to yourself")
			return
		}
		chk, err := checks_sql.CreateCheck(r.Context(), pool, checks_sql.CreateParams{
			CreatorID:      senderID,
			TotalAmount:    req.Amount,
			MaxClaims:      1,
			TargetPlayerID: peer.PlayerID,
			RequireXId:     false,
			Message:        req.Note,
		})
		if err != nil {
			if errors.Is(err, checks_sql.ErrInsufficientFunds) {
				writeErr(w, http.StatusPaymentRequired, "insufficient balance")
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		msg, err := chat_sql.InsertCheckMessage(r.Context(), pool, senderID, peer.ID, user.PlayerID, peer.PlayerID, chk.Code, chk.TotalAmount, req.Note)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not send check message")
			return
		}
		hub.Publish(senderID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		hub.Publish(peer.ID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(msg)
	}
}

func TypingHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ToPlayerID string `json:"toPlayerId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ToPlayerID == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, strings.TrimSpace(req.ToPlayerID))
		if err == nil {
			hub.Publish(peer.ID, "typing", map[string]any{"fromPlayerId": user.PlayerID})
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func TransferHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ToPlayerID string  `json:"toPlayerId"`
			Amount     float64 `json:"amount"`
			Note       string  `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		if err := bankcards_sql.ValidateCardAmount(req.Amount); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		note, err := transfer_sql.NormalizeTransferNote(req.Note)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		senderID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "sender not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, strings.TrimSpace(req.ToPlayerID))
		if err != nil {
			writeErr(w, http.StatusNotFound, "recipient not found")
			return
		}
		if senderID == peer.ID {
			writeErr(w, http.StatusBadRequest, "cannot send to yourself")
			return
		}
		blocked, _ := chat_sql.IsBlockedEitherWay(r.Context(), pool, senderID, peer.ID)
		if blocked {
			writeErr(w, http.StatusForbidden, "messaging is blocked")
			return
		}
		transferID, _, err := transfer_sql.ExecuteTransfer(r.Context(), pool, senderID, peer.ID, req.Amount, note)
		if err != nil {
			if errors.Is(err, transfer_sql.ErrInsufficientBalance) {
				writeErr(w, http.StatusPaymentRequired, "insufficient balance")
				return
			}
			writeErr(w, http.StatusInternalServerError, "transfer failed")
			return
		}
		xp := battlepass_sql.AwardTransferXP(r.Context(), pool, senderID, req.Amount)
		if xp > 0 {
			transfer_sql.SetXpAwarded(r.Context(), pool, transferID, xp)
		}
		battlepass_sql.BPTrackEvent(r.Context(), pool, senderID, fmt.Sprintf("transfer:%d", transferID), "transfer_sent_usd", req.Amount)

		refCode := fmt.Sprintf("TRF-%d", transferID)
		if detail, dErr := transfer_sql.GetTransferDetail(r.Context(), pool, transferID, senderID); dErr == nil && detail.ReferenceCode != "" {
			refCode = detail.ReferenceCode
		}

		msg, err := chat_sql.InsertTransferMessage(r.Context(), pool, senderID, peer.ID, user.PlayerID, peer.PlayerID, transferID, req.Amount, refCode, note)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "transfer sent but chat record failed")
			return
		}
		hub.Publish(senderID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		hub.Publish(peer.ID, "message", map[string]any{"message": msg, "senderUsername": user.Username})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(msg)
	}
}

func ReactHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			MessageID int64  `json:"messageId"`
			Emoji     string `json:"emoji"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MessageID <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		sID, rID, reactions, err := chat_sql.ToggleReaction(r.Context(), pool, req.MessageID, userID, user.PlayerID, req.Emoji)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		payload := map[string]any{"messageId": req.MessageID, "reactions": reactions}
		hub.Publish(sID, "reaction", payload)
		hub.Publish(rID, "reaction", payload)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(payload)
	}
}

func DeleteHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			MessageID int64 `json:"messageId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MessageID <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		sID, rID, err := chat_sql.DeleteMessage(r.Context(), pool, req.MessageID, userID)
		if err != nil {
			if errors.Is(err, chat_sql.ErrMsgNotFound) {
				writeErr(w, http.StatusNotFound, "message not found")
				return
			}
			writeErr(w, http.StatusInternalServerError, "could not delete message")
			return
		}
		payload := map[string]any{"messageId": req.MessageID}
		hub.Publish(sID, "message_deleted", payload)
		hub.Publish(rID, "message_deleted", payload)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "messageId": req.MessageID})
	}
}

func PeerSettingsHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			PeerPlayerID string `json:"peerPlayerId"`
			Archived     *bool  `json:"archived"`
			Muted        *bool  `json:"muted"`
			Blocked      *bool  `json:"blocked"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.PeerPlayerID == "" {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		peer, err := users_sql.GetUserByIdentifier(r.Context(), pool, strings.TrimSpace(req.PeerPlayerID))
		if err != nil {
			writeErr(w, http.StatusNotFound, "peer not found")
			return
		}
		s, err := chat_sql.SetPeerSettings(r.Context(), pool, userID, peer.ID, req.Archived, req.Muted, req.Blocked)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not save settings")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s)
	}
}

func PrefsHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var req struct {
			ArchiveNonFriends    *bool `json:"archiveNonFriends"`
			NotificationsEnabled *bool `json:"notificationsEnabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		p, err := chat_sql.SetPrefs(r.Context(), pool, userID, req.ArchiveNonFriends, req.NotificationsEnabled)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not save prefs")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
	}
}

func StreamHandler(pool *pgxpool.Pool, hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth_http.UserFromContext(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeErr(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}
		userID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, user.PlayerID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		ch, unsub := hub.Subscribe(userID, user.PlayerID)
		defer unsub()

		fmt.Fprintf(w, ": connected\n\n")
		flusher.Flush()

		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case data := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
			case <-ticker.C:
				fmt.Fprintf(w, ": ping\n\n")
				flusher.Flush()
			}
		}
	}
}
