package poker_sql

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"xwallet-server/bankcards_sql"
)

func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

type PokerPlayer struct {
	ID           string    `json:"id"`           // user ID or bot UUID
	UserID       int       `json:"userId"`       // 0 for bots
	Name         string    `json:"name"`
	Avatar       string    `json:"avatar"`
	Chips        float64   `json:"chips"`
	CurrentBet   float64   `json:"currentBet"`
	RoundBet     float64   `json:"roundBet"`     // Bet in current street
	TotalBet     float64   `json:"totalBet"`     // Total bet in hand
	HoleCards    []Card    `json:"holeCards"`
	IsBot        bool      `json:"isBot"`
	Folded       bool      `json:"folded"`
	AllIn        bool      `json:"allIn"`
	HasActed     bool      `json:"hasActed"`
	LastAction   string    `json:"lastAction"`   // "check", "call", "raise", "fold", "all-in"
	SeatIndex    int       `json:"seatIndex"`
}

type SidePot struct {
	Amount       float64  `json:"amount"`
	EligibleIDs  []string `json:"eligibleIds"`
}

type WinnerInfo struct {
	PlayerID    string         `json:"playerId"`
	Name        string         `json:"name"`
	Amount      float64        `json:"amount"`
	Hand        HandEvaluation `json:"hand"`
}

// SessionSettlement — результат игрока относительно бай-ина.
// Net = фишки на руках (или кэшаут) − бай-ин. История берёт только Cashed.
type SessionSettlement struct {
	UserID  int     `json:"userId"`
	Net     float64 `json:"net"`
	Payout  float64 `json:"payout"`
	Wagered float64 `json:"wagered"`
	Hands   int     `json:"hands"`
	Cashed  bool    `json:"cashed"`
}

type PokerRoomDTO struct {
	ID             int64        `json:"id"`
	Code           string       `json:"code"`
	RoomType       string       `json:"roomType"`
	Status         string       `json:"status"`
	BuyIn          float64      `json:"buyIn"`
	SmallBlind     float64      `json:"smallBlind"`
	BigBlind       float64      `json:"bigBlind"`
	BotCount       int          `json:"botCount"`
	DealerPos      int          `json:"dealerPos"`
	CurrentTurn    int          `json:"currentTurn"`
	Stage          string       `json:"stage"` // "preflop", "flop", "turn", "river", "showdown", "finished"
	Pot            float64      `json:"pot"`
	CurrentBet     float64      `json:"currentBet"`
	MinRaise       float64      `json:"minRaise"`
	CommunityCards []Card       `json:"communityCards"`
	Players        []PokerPlayer `json:"players"`
	SidePots       []SidePot    `json:"sidePots"`
	Winners        []WinnerInfo `json:"winners"`
	YourSeat       int          `json:"yourSeat"`
	CanCheck       bool         `json:"canCheck"`
	CanCall        bool         `json:"canCall"`
	CallAmount     float64      `json:"callAmount"`
	CanRaise       bool         `json:"canRaise"`
	MinRaiseAmount float64      `json:"minRaiseAmount"`
	MaxRaiseAmount float64      `json:"maxRaiseAmount"`
	CanFold        bool         `json:"canFold"`
	CanAllIn       bool         `json:"canAllIn"`
	Revision       int          `json:"revision"`
	CanUndo        bool         `json:"canUndo"`
	UndoLeft       int          `json:"undoLeft"`
	LastStep       string       `json:"lastStep,omitempty"`
}

// Generate unique 4-digit code for private room or random code
func generateRoomCode() string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	n := int(b[0])<<8 + int(b[1])
	code := fmt.Sprintf("%04d", n%10000)
	if code == "0000" {
		return "1024"
	}
	return code
}

var botNames = []string{"Alex Morgan", "Elena Rostova", "Marcus Vance", "Sophia Chen", "David Sterling", "Victor King"}
var botAvatars = []string{"bot1", "bot2", "bot3", "bot4", "bot5", "bot6"}

// CreateRoom initializes a poker room
func CreateRoom(ctx context.Context, pool *pgxpool.Pool, userID int, userName string, roomType string, buyIn float64, botCount int) (*PokerRoomDTO, error) {
	if buyIn == 0 {
		buyIn = 100
	}
	if buyIn < 20 {
		return nil, errors.New("Minimum buy-in is $20")
	}
	if buyIn > 1000 {
		return nil, errors.New("Maximum buy-in is $1,000")
	}
	if botCount < 2 {
		botCount = 2
	}
	if botCount > 4 {
		botCount = 4
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Deduct buy-in from user balance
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

	code := generateRoomCode()
	sb := roundMoney(buyIn * 0.05)
	if sb < 1 {
		sb = 1
	}
	bb := roundMoney(sb * 2)

	// Create user player
	userPlayer := PokerPlayer{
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
		Folded:     false,
		AllIn:      false,
		HasActed:   false,
		SeatIndex:  0,
	}

	players := []PokerPlayer{userPlayer}

	if roomType == "local" {
		for i := 0; i < botCount; i++ {
			bName := botNames[i%len(botNames)]
			bAvatar := botAvatars[i%len(botAvatars)]
			botPlayer := PokerPlayer{
				ID:         fmt.Sprintf("bot_%d", i+1),
				UserID:     0,
				Name:       bName,
				Avatar:     bAvatar,
				Chips:      buyIn,
				CurrentBet: 0,
				RoundBet:   0,
				TotalBet:   0,
				HoleCards:  []Card{},
				IsBot:      true,
				Folded:     false,
				AllIn:      false,
				HasActed:   false,
				SeatIndex:  i + 1,
			}
			players = append(players, botPlayer)
		}
	}

	deck, err := NewDeck()
	if err != nil {
		return nil, err
	}

	// Deal 2 cards to each player
	for i := range players {
		var c1, c2 Card
		c1, deck = DrawCard(deck)
		c2, deck = DrawCard(deck)
		players[i].HoleCards = []Card{c1, c2}
	}

	dealerPos := 0
	sbPos := (dealerPos + 1) % len(players)
	bbPos := (dealerPos + 2) % len(players)
	firstTurn := (dealerPos + 3) % len(players)
	if len(players) == 2 {
		sbPos = dealerPos
		bbPos = (dealerPos + 1) % len(players)
		firstTurn = sbPos
	}

	// Post blinds
	postAmountSB := math.Min(sb, players[sbPos].Chips)
	players[sbPos].Chips = roundMoney(players[sbPos].Chips - postAmountSB)
	players[sbPos].RoundBet = postAmountSB
	players[sbPos].TotalBet = postAmountSB

	postAmountBB := math.Min(bb, players[bbPos].Chips)
	players[bbPos].Chips = roundMoney(players[bbPos].Chips - postAmountBB)
	players[bbPos].RoundBet = postAmountBB
	players[bbPos].TotalBet = postAmountBB

	pot := roundMoney(postAmountSB + postAmountBB)
	currentBet := bb
	minRaise := bb
	status := "playing"
	stage := "preflop"
	community := []Card{}
	winners := []WinnerInfo{}

	deckBytes, _ := json.Marshal(deck)
	commBytes, _ := json.Marshal(community)
	playersBytes, _ := json.Marshal(players)
	sidePotsBytes, _ := json.Marshal([]SidePot{})
	winnersBytes, _ := json.Marshal(winners)
	settlementsBytes, _ := json.Marshal(touchSettlement(nil, userID, buyIn, buyIn, false, false))

	var roomID int64
	err = tx.QueryRow(ctx, `
INSERT INTO poker_rooms (
	code, room_type, status, creator_id, buy_in, small_blind, big_blind,
	bot_count, dealer_pos, current_turn, stage, pot, current_bet, min_raise,
	deck_json, community_json, players_json, side_pots_json, winners_json,
	settlements_json
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
RETURNING id;`,
		code, roomType, status, userID, buyIn, sb, bb, botCount, dealerPos, firstTurn,
		stage, pot, currentBet, minRaise, deckBytes, commBytes, playersBytes, sidePotsBytes, winnersBytes,
		settlementsBytes,
	).Scan(&roomID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return GetRoomState(ctx, pool, roomID, userID)
}

// GetRoomState builds the DTO, censoring bot/opponent hole cards if not in showdown
func GetRoomState(ctx context.Context, pool *pgxpool.Pool, roomID int64, userID int) (*PokerRoomDTO, error) {
	var (
		id             int64
		code           string
		roomType       string
		status         string
		buyIn          float64
		sb             float64
		bb             float64
		botCount       int
		dealerPos      int
		currentTurn    int
		stage          string
		pot            float64
		currentBet     float64
		minRaise       float64
		communityBytes []byte
		playersBytes   []byte
		sidePotsBytes  []byte
		winnersBytes   []byte
		revision       int
		undoUntil      *time.Time
	)

	err := pool.QueryRow(ctx, `
SELECT id, code, room_type, status, buy_in, small_blind, big_blind, bot_count,
       dealer_pos, current_turn, stage, pot, current_bet, min_raise,
       community_json, players_json, side_pots_json, winners_json,
       revision, undo_until
FROM poker_rooms
WHERE id = $1;`, roomID).Scan(
		&id, &code, &roomType, &status, &buyIn, &sb, &bb, &botCount,
		&dealerPos, &currentTurn, &stage, &pot, &currentBet, &minRaise,
		&communityBytes, &playersBytes, &sidePotsBytes, &winnersBytes,
		&revision, &undoUntil,
	)
	if err != nil {
		return nil, err
	}

	var communityCards []Card
	var players []PokerPlayer
	var sidePots []SidePot
	var winners []WinnerInfo

	_ = json.Unmarshal(communityBytes, &communityCards)
	_ = json.Unmarshal(playersBytes, &players)
	_ = json.Unmarshal(sidePotsBytes, &sidePots)
	_ = json.Unmarshal(winnersBytes, &winners)

	yourSeat := -1
	for i, p := range players {
		if p.UserID == userID {
			yourSeat = i
			break
		}
	}

	// Mask opponent cards unless showdown or finished
	isRevealed := (stage == "showdown" || stage == "finished")
	maskedPlayers := make([]PokerPlayer, len(players))
	copy(maskedPlayers, players)
	for i := range maskedPlayers {
		if maskedPlayers[i].UserID != userID && !isRevealed {
			maskedHole := make([]Card, len(maskedPlayers[i].HoleCards))
			for j := range maskedHole {
				maskedHole[j] = Card{Rank: "?", Suit: "?"}
			}
			maskedPlayers[i].HoleCards = maskedHole
		}
	}

	// Calculate action possibilities for user
	canCheck := false
	canCall := false
	callAmount := 0.0
	canRaise := false
	minRaiseAmount := 0.0
	maxRaiseAmount := 0.0
	canFold := false
	canAllIn := false

	if yourSeat >= 0 && currentTurn == yourSeat && status == "playing" && stage != "showdown" && stage != "finished" {
		me := players[yourSeat]
		if !me.Folded && !me.AllIn {
			toCall := roundMoney(currentBet - me.RoundBet)
			if toCall < 0 {
				toCall = 0
			}
			// Если игрок уже действовал и доплачивать нечего — его ход завершён.
			if !(me.HasActed && toCall <= 0) {
				if toCall <= 0 {
					canCheck = true
				} else {
					canCall = me.Chips > 0
					callAmount = math.Min(me.Chips, toCall)
				}
				canFold = true
				if me.Chips > toCall {
					canRaise = true
					minRaiseAmount = math.Min(me.Chips, roundMoney(toCall+minRaise))
					maxRaiseAmount = me.Chips
				}
				canAllIn = me.Chips > 0
			}
		}
	}

	canUndo := false
	undoLeft := 0
	if roomType == "local" && undoUntil != nil && time.Now().Before(*undoUntil) {
		canUndo = true
		undoLeft = int(time.Until(*undoUntil).Seconds())
		if undoLeft < 1 {
			undoLeft = 1
		}
	}

	return &PokerRoomDTO{
		ID:             id,
		Code:           code,
		RoomType:       roomType,
		Status:         status,
		BuyIn:          buyIn,
		SmallBlind:     sb,
		BigBlind:       bb,
		BotCount:       botCount,
		DealerPos:      dealerPos,
		CurrentTurn:    currentTurn,
		Stage:          stage,
		Pot:            roundMoney(pot),
		CurrentBet:     roundMoney(currentBet),
		MinRaise:       roundMoney(minRaise),
		CommunityCards: communityCards,
		Players:        maskedPlayers,
		SidePots:       sidePots,
		Winners:        winners,
		YourSeat:       yourSeat,
		CanCheck:       canCheck,
		CanCall:        canCall,
		CallAmount:     roundMoney(callAmount),
		CanRaise:       canRaise,
		MinRaiseAmount: roundMoney(minRaiseAmount),
		MaxRaiseAmount: roundMoney(maxRaiseAmount),
		CanFold:        canFold,
		CanAllIn:       canAllIn,
		Revision:       revision,
		CanUndo:        canUndo,
		UndoLeft:       undoLeft,
	}, nil
}
