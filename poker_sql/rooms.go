package poker_sql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/bankcards_sql"
)

type PublicRoomSummary struct {
	ID         int64   `json:"id"`
	Code       string  `json:"code"`
	RoomType   string  `json:"roomType"`
	Status     string  `json:"status"`
	BuyIn      float64 `json:"buyIn"`
	SmallBlind float64 `json:"smallBlind"`
	BigBlind   float64 `json:"bigBlind"`
	PlayerCount int    `json:"playerCount"`
	MaxPlayers  int    `json:"maxPlayers"`
	Pot        float64 `json:"pot"`
	Stage      string  `json:"stage"`
}

// ListPublicRooms returns active public rooms available for joining
func ListPublicRooms(ctx context.Context, pool *pgxpool.Pool) ([]PublicRoomSummary, error) {
	rows, err := pool.Query(ctx, `
SELECT id, code, room_type, status, buy_in, small_blind, big_blind, stage, pot, players_json
FROM poker_rooms
WHERE room_type = 'public' AND status = 'playing'
ORDER BY id DESC
LIMIT 20;`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []PublicRoomSummary
	for rows.Next() {
		var s PublicRoomSummary
		var playersBytes []byte
		if err := rows.Scan(&s.ID, &s.Code, &s.RoomType, &s.Status, &s.BuyIn, &s.SmallBlind, &s.BigBlind, &s.Stage, &s.Pot, &playersBytes); err != nil {
			continue
		}
		var players []PokerPlayer
		_ = json.Unmarshal(playersBytes, &players)
		s.PlayerCount = len(players)
		s.MaxPlayers = 6
		s.Pot = roundMoney(s.Pot)
		result = append(result, s)
	}
	return result, nil
}

// JoinRoom allows a player to join an existing room by ID or code
func JoinRoom(ctx context.Context, pool *pgxpool.Pool, userID int, userName string, code string, roomID int64) (*PokerRoomDTO, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var targetID int64
	var buyIn float64
	var playersBytes []byte

	if roomID > 0 {
		err = tx.QueryRow(ctx, `
SELECT id, buy_in, players_json FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(&targetID, &buyIn, &playersBytes)
	} else {
		err = tx.QueryRow(ctx, `
SELECT id, buy_in, players_json FROM poker_rooms
WHERE code = $1 FOR UPDATE;`, code).Scan(&targetID, &buyIn, &playersBytes)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("Room not found")
		}
		return nil, err
	}

	var players []PokerPlayer
	_ = json.Unmarshal(playersBytes, &players)

	// Check if already in room
	alreadyIn := false
	for _, p := range players {
		if p.UserID == userID {
			alreadyIn = true
			break
		}
	}

	if !alreadyIn {
		if len(players) >= 6 {
			return nil, errors.New("Room is full (max 6 players)")
		}

		// Deduct buy-in
		funding, err := bankcards_sql.ResolveFundingSource(ctx, tx, userID)
		if err != nil {
			return nil, err
		}
		if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, -buyIn); err != nil {
			if errors.Is(err, bankcards_sql.ErrInsufficientFunds) {
				return nil, errors.New("Insufficient funds for buy-in")
			}
			return nil, err
		}

		newPlayer := PokerPlayer{
			ID:         fmt.Sprintf("user_%d", userID),
			UserID:     userID,
			Name:       userName,
			Avatar:     "user",
			Chips:      buyIn,
			CurrentBet: 0,
			RoundBet:   0,
			TotalBet:   0,
			HoleCards:  []Card{},
			IsBot:      false,
			Folded:     true, // wait for next hand if joined mid-game
			AllIn:      false,
			HasActed:   true,
			SeatIndex:  len(players),
		}
		players = append(players, newPlayer)

		updatedPlayersBytes, _ := json.Marshal(players)
		_, err = tx.Exec(ctx, `
UPDATE poker_rooms
SET players_json = $1, updated_at = now()
WHERE id = $2;`, updatedPlayersBytes, targetID)
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return GetRoomState(ctx, pool, targetID, userID)
}

// NextHand resets the deck and starts the next hand in the room
func NextHand(ctx context.Context, pool *pgxpool.Pool, roomID int64, userID int) (*PokerRoomDTO, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var (
		id          int64
		roomType    string
		dealerPos   int
		sb          float64
		bb          float64
		playersJSON []byte
	)

	err = tx.QueryRow(ctx, `
SELECT id, room_type, dealer_pos, small_blind, big_blind, players_json
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(&id, &roomType, &dealerPos, &sb, &bb, &playersJSON)
	if err != nil {
		return nil, err
	}

	var players []PokerPlayer
	_ = json.Unmarshal(playersJSON, &players)

	// Filter out broke players or replenish bots
	var activePlayers []PokerPlayer
	for _, p := range players {
		if p.Chips <= 0 {
			if p.IsBot {
				p.Chips = bb * 20
				activePlayers = append(activePlayers, p)
			}
		} else {
			activePlayers = append(activePlayers, p)
		}
	}

	if len(activePlayers) < 2 {
		return nil, errors.New("Not enough players to continue")
	}

	for i := range activePlayers {
		activePlayers[i].SeatIndex = i
		activePlayers[i].Folded = false
		activePlayers[i].AllIn = false
		activePlayers[i].HasActed = false
		activePlayers[i].RoundBet = 0
		activePlayers[i].TotalBet = 0
		activePlayers[i].CurrentBet = 0
		activePlayers[i].LastAction = ""
		activePlayers[i].HoleCards = []Card{}
	}

	deck, err := NewDeck()
	if err != nil {
		return nil, err
	}

	// Deal 2 cards
	for i := range activePlayers {
		var c1, c2 Card
		c1, deck = DrawCard(deck)
		c2, deck = DrawCard(deck)
		activePlayers[i].HoleCards = []Card{c1, c2}
	}

	newDealer := (dealerPos + 1) % len(activePlayers)
	sbPos := (newDealer + 1) % len(activePlayers)
	bbPos := (newDealer + 2) % len(activePlayers)
	firstTurn := (newDealer + 3) % len(activePlayers)
	if len(activePlayers) == 2 {
		sbPos = newDealer
		bbPos = (newDealer + 1) % len(activePlayers)
		firstTurn = sbPos
	}

	// Post blinds
	postAmountSB := math.Min(sb, activePlayers[sbPos].Chips)
	activePlayers[sbPos].Chips = roundMoney(activePlayers[sbPos].Chips - postAmountSB)
	activePlayers[sbPos].RoundBet = postAmountSB
	activePlayers[sbPos].TotalBet = postAmountSB

	postAmountBB := math.Min(bb, activePlayers[bbPos].Chips)
	activePlayers[bbPos].Chips = roundMoney(activePlayers[bbPos].Chips - postAmountBB)
	activePlayers[bbPos].RoundBet = postAmountBB
	activePlayers[bbPos].TotalBet = postAmountBB

	pot := roundMoney(postAmountSB + postAmountBB)
	currentBet := bb
	minRaise := bb
	status := "playing"
	stage := "preflop"
	community := []Card{}
	winners := []WinnerInfo{}

	// Для онлайн-комнат сразу прокручиваем ботов; для локального лобби клиент шагает плавно через /poker/step
	if roomType != "local" {
		runBotTurns(&status, &stage, &firstTurn, newDealer, bb, &pot, &currentBet, &minRaise, &deck, &community, activePlayers, &winners, false)
	}

	deckBytes, _ := json.Marshal(deck)
	commBytes, _ := json.Marshal(community)
	playersBytes, _ := json.Marshal(activePlayers)
	sidePotsBytes, _ := json.Marshal([]SidePot{})
	winnersBytes, _ := json.Marshal(winners)

	_, err = tx.Exec(ctx, `
UPDATE poker_rooms
SET status = $1, stage = $2, dealer_pos = $3, current_turn = $4,
    pot = $5, current_bet = $6, min_raise = $7, deck_json = $8, community_json = $9,
    players_json = $10, side_pots_json = $11, winners_json = $12,
    undo_json = NULL, undo_until = NULL, revision = revision + 1, updated_at = now()
WHERE id = $13;`,
		status, stage, newDealer, firstTurn, pot, currentBet, minRaise,
		deckBytes, commBytes, playersBytes, sidePotsBytes, winnersBytes, id,
	)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return GetRoomState(ctx, pool, id, userID)
}
