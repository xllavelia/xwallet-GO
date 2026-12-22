package transfer_http

import (
	"encoding/json"
	"fmt"
	"net/http"

	"xwallet-server/auth_http"
	"xwallet-server/bankcards_sql"
	"xwallet-server/battlepass_sql"
	"xwallet-server/transfer_sql"
	"xwallet-server/users_sql"

	"github.com/jackc/pgx/v5/pgxpool"
)

type sendTransferRequest struct {
	RecipientPlayerID   string  `json:"recipientPlayerId"`
	RecipientCardNumber string  `json:"recipientCardNumber"`
	Amount              float64 `json:"amount"`
	Note                string  `json:"note"`
}

func toDetailResponse(d transfer_sql.TransferDetail) map[string]interface{} {
	return map[string]interface{}{
		"id": d.ID, "direction": d.Direction, "amount": d.Amount, "feeAmount": d.FeeAmount,
		"counterpartyUsername": d.CounterpartyUsername, "counterpartyPlayerId": d.CounterpartyPlayerID,
		"referenceCode": d.ReferenceCode, "status": d.Status, "note": d.Note,
		"createdAt": d.CreatedAt.Format("2006-01-02T15:04:05Z"), "xpAwarded": d.XpAwarded,
	}
}

func SendTransferHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		authUser, ok := auth_http.UserFromContext(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req sendTransferRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if err := bankcards_sql.ValidateCardAmount(req.Amount); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		note, err := transfer_sql.NormalizeTransferNote(req.Note)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}

		senderID, err := users_sql.GetInternalIDByPlayerID(r.Context(), pool, authUser.PlayerID)
		if err != nil {
			http.Error(w, "sender not found", http.StatusNotFound)
			return
		}

		var recipientID int
		if req.RecipientCardNumber != "" {
			recipientID, _, err = bankcards_sql.ResolveByCardNumber(r.Context(), pool, req.RecipientCardNumber)
			if err != nil {
				http.Error(w, "no user found with this card number", http.StatusNotFound)
				return
			}
		} else {
			recipientID, err = users_sql.GetInternalIDByPlayerID(r.Context(), pool, req.RecipientPlayerID)
			if err != nil {
				http.Error(w, "recipient not found", http.StatusNotFound)
				return
			}
		}

		if senderID == recipientID {
			http.Error(w, "cannot send to yourself", http.StatusBadRequest)
			return
		}

		transferID, _, err := transfer_sql.ExecuteTransfer(r.Context(), pool, senderID, recipientID, req.Amount, note)
		if err != nil {
			if err == transfer_sql.ErrInsufficientBalance {
				http.Error(w, "insufficient balance", http.StatusPaymentRequired)
				return
			}
			http.Error(w, "transfer failed: "+err.Error(), http.StatusInternalServerError)
			return
		}

		xpAwarded := battlepass_sql.AwardTransferXP(r.Context(), pool, senderID, req.Amount)
		if xpAwarded > 0 {
			transfer_sql.SetXpAwarded(r.Context(), pool, transferID, xpAwarded)
		}
		battlepass_sql.BPTrackEvent(r.Context(), pool, senderID,
			fmt.Sprintf("transfer:%d", transferID), "transfer_sent_usd", req.Amount)

		detail, err := transfer_sql.GetTransferDetail(r.Context(), pool, transferID, senderID)
		if err != nil {
			http.Error(w, "transfer completed but detail load failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(toDetailResponse(detail))
	}
}
