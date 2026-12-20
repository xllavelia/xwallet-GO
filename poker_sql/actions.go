package poker_sql

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/bankcards_sql"
)

// settleShowdown оценивает активных игроков и распределяет банк по стекам за столом.
// Кошелёк не трогаем — возврат остатка фишек происходит при выходе из комнаты (LeaveRoom).
func settleShowdown(players []PokerPlayer, community []Card, pot float64) ([]WinnerInfo, []PokerPlayer) {
	type evaluatedPlayer struct {
		player PokerPlayer
		eval   HandEvaluation
	}

	var active []evaluatedPlayer
	for _, p := range players {
		if !p.Folded {
			all7 := make([]Card, 0, len(p.HoleCards)+len(community))
			all7 = append(all7, p.HoleCards...)
			all7 = append(all7, community...)
			eval := Evaluate7(all7)
			active = append(active, evaluatedPlayer{player: p, eval: eval})
		}
	}

	if len(active) == 0 {
		return nil, players
	}

	// Единственный оставшийся игрок (все остальные сбросили)
	if len(active) == 1 {
		winner := active[0]
		winAmount := roundMoney(pot)
		for i := range players {
			if players[i].ID == winner.player.ID {
				players[i].Chips = roundMoney(players[i].Chips + winAmount)
				break
			}
		}
		return []WinnerInfo{
			{
				PlayerID: winner.player.ID,
				Name:     winner.player.Name,
				Amount:   winAmount,
				Hand:     winner.eval,
			},
		}, players
	}

	// Находим лучшую комбинацию
	var bestScore int64 = -1
	for _, ap := range active {
		if ap.eval.Score > bestScore {
			bestScore = ap.eval.Score
		}
	}

	var bestPlayers []evaluatedPlayer
	for _, ap := range active {
		if ap.eval.Score == bestScore {
			bestPlayers = append(bestPlayers, ap)
		}
	}

	splitAmount := roundMoney(pot / float64(len(bestPlayers)))
	remainder := roundMoney(pot - splitAmount*float64(len(bestPlayers)))
	var winners []WinnerInfo

	for idx, bp := range bestPlayers {
		payout := splitAmount
		if idx == 0 {
			payout = roundMoney(payout + remainder)
		}
		for i := range players {
			if players[i].ID == bp.player.ID {
				players[i].Chips = roundMoney(players[i].Chips + payout)
				break
			}
		}
		winners = append(winners, WinnerInfo{
			PlayerID: bp.player.ID,
			Name:     bp.player.Name,
			Amount:   payout,
			Hand:     bp.eval,
		})
	}

	return winners, players
}

// advanceStreet переводит раздачу на следующую улицу: preflop -> flop -> turn -> river -> showdown
func advanceStreet(deck []Card, community []Card, stage string) ([]Card, []Card, string) {
	switch stage {
	case "preflop":
		_, deck = DrawCard(deck) // burn
		var c1, c2, c3 Card
		c1, deck = DrawCard(deck)
		c2, deck = DrawCard(deck)
		c3, deck = DrawCard(deck)
		community = append(community, c1, c2, c3)
		return deck, community, "flop"
	case "flop":
		_, deck = DrawCard(deck) // burn
		var c Card
		c, deck = DrawCard(deck)
		community = append(community, c)
		return deck, community, "turn"
	case "turn":
		_, deck = DrawCard(deck) // burn
		var c Card
		c, deck = DrawCard(deck)
		community = append(community, c)
		return deck, community, "river"
	case "river":
		return deck, community, "showdown"
	default:
		return deck, community, "finished"
	}
}

func isStreetComplete(players []PokerPlayer, currentBet float64) bool {
	activeCount := 0
	for _, p := range players {
		if !p.Folded {
			activeCount++
		}
	}
	if activeCount <= 1 {
		return true
	}
	for _, p := range players {
		if !p.Folded && !p.AllIn {
			if !p.HasActed || p.RoundBet != currentBet {
				return false
			}
		}
	}
	return true
}

func getNextActiveSeat(players []PokerPlayer, startSeat int) int {
	n := len(players)
	if n == 0 {
		return 0
	}
	for i := 1; i <= n; i++ {
		seat := (startSeat + i) % n
		if !players[seat].Folded && !players[seat].AllIn {
			return seat
		}
	}
	return startSeat
}

// botPreflopStrength оценивает силу стартовой руки (0..1) для адекватного поведения ботов
func botPreflopStrength(cards []Card) float64 {
	if len(cards) < 2 {
		return 0.2
	}
	v1 := rankToValue(cards[0].Rank)
	v2 := rankToValue(cards[1].Rank)
	if v1 < v2 {
		v1, v2 = v2, v1
	}
	suited := cards[0].Suit == cards[1].Suit
	if v1 == v2 {
		return 0.55 + float64(v1)/30.0
	}
	score := float64(v1+v2) / 30.0
	if suited {
		score += 0.12
	}
	if v1-v2 <= 2 {
		score += 0.08
	}
	if score > 0.98 {
		score = 0.98
	}
	return score
}

type stepKind int

const (
	stepNone stepKind = iota
	stepMoved
	stepStreet
	stepBot
	stepShowdown
	stepHuman
)

type roomUndo struct {
	Status      string        `json:"status"`
	Stage       string        `json:"stage"`
	DealerPos   int           `json:"dealerPos"`
	CurrentTurn int           `json:"currentTurn"`
	Pot         float64       `json:"pot"`
	CurrentBet  float64       `json:"currentBet"`
	MinRaise    float64       `json:"minRaise"`
	Deck        []Card        `json:"deck"`
	Community   []Card        `json:"community"`
	Players     []PokerPlayer `json:"players"`
	SidePots    []SidePot     `json:"sidePots"`
	Winners     []WinnerInfo  `json:"winners"`
	Settlements []SessionSettlement `json:"settlements"`
}

func touchSettlement(list []SessionSettlement, userID int, chips, buyIn float64, addHand, cash bool) []SessionSettlement {
	if list == nil {
		list = []SessionSettlement{}
	}
	idx := -1
	for i := range list {
		if list[i].UserID == userID {
			idx = i
			break
		}
	}
	hands := 0
	if idx >= 0 {
		hands = list[idx].Hands
	}
	if addHand {
		hands++
	}
	entry := SessionSettlement{
		UserID:  userID,
		Net:     roundMoney(chips - buyIn),
		Payout:  roundMoney(chips),
		Wagered: roundMoney(buyIn),
		Hands:   hands,
		Cashed:  cash,
	}
	if idx >= 0 && !cash {
		entry.Cashed = list[idx].Cashed
	}
	if idx >= 0 {
		list[idx] = entry
		return list
	}
	return append(list, entry)
}

func bookShowdown(list []SessionSettlement, players []PokerPlayer, buyIn float64) []SessionSettlement {
	for _, p := range players {
		if p.IsBot || p.UserID <= 0 {
			continue
		}
		list = touchSettlement(list, p.UserID, p.Chips, buyIn, true, false)
	}
	return list
}

// stepOnce двигает раздачу ровно на один видимый шаг: смена улицы, ход бота или шоудаун.
func stepOnce(
	status *string,
	stage *string,
	currentTurn *int,
	dealerPos int,
	bb float64,
	pot *float64,
	currentBet *float64,
	minRaise *float64,
	deck *[]Card,
	community *[]Card,
	players []PokerPlayer,
	winners *[]WinnerInfo,
) stepKind {
	if *status != "playing" {
		return stepNone
	}

	activeNonFolded := 0
	for _, pl := range players {
		if !pl.Folded {
			activeNonFolded++
		}
	}
	if activeNonFolded <= 1 {
		*stage = "showdown"
		*winners, _ = settleShowdown(players, *community, *pot)
		*status = "finished"
		return stepShowdown
	}

	if isStreetComplete(players, *currentBet) {
		if *stage == "river" {
			*stage = "showdown"
			*winners, _ = settleShowdown(players, *community, *pot)
			*status = "finished"
			return stepShowdown
		}
		*deck, *community, *stage = advanceStreet(*deck, *community, *stage)
		*currentBet = 0
		*minRaise = bb
		for i := range players {
			players[i].RoundBet = 0
			players[i].HasActed = false
			players[i].LastAction = ""
		}
		canAct := 0
		for _, pl := range players {
			if !pl.Folded && !pl.AllIn {
				canAct++
			}
		}
		if canAct <= 1 && *currentBet == 0 {
			for i := range players {
				if !players[i].Folded && !players[i].AllIn {
					players[i].HasActed = true
				}
			}
		}
		*currentTurn = getNextActiveSeat(players, dealerPos)
		return stepStreet
	}

	if *currentTurn < 0 || *currentTurn >= len(players) {
		return stepNone
	}
	cur := &players[*currentTurn]
	if cur.Folded || cur.AllIn || (cur.HasActed && roundMoney(cur.RoundBet) == roundMoney(*currentBet)) {
		next := getNextActiveSeat(players, *currentTurn)
		if next == *currentTurn {
			return stepNone
		}
		*currentTurn = next
		return stepMoved
	}
	if !cur.IsBot {
		return stepHuman
	}

	botToCall := roundMoney(*currentBet - cur.RoundBet)
	if botToCall < 0 {
		botToCall = 0
	}

	strength := botPreflopStrength(cur.HoleCards)
	if len(*community) >= 3 {
		allAvail := make([]Card, 0, len(cur.HoleCards)+len(*community))
		allAvail = append(allAvail, cur.HoleCards...)
		allAvail = append(allAvail, *community...)
		eval := Evaluate7(allAvail)
		strength = float64(eval.Category) / 7.5
		if strength > 0.99 {
			strength = 0.99
		}
	}

	rnd := rand.Float64()
	if botToCall == 0 {
		if strength >= 0.58 && rnd < 0.45 && cur.Chips >= *minRaise {
			betAmt := math.Min(cur.Chips, roundMoney(bb*2))
			if betAmt <= 0 {
				betAmt = cur.Chips
			}
			cur.Chips = roundMoney(cur.Chips - betAmt)
			cur.RoundBet = roundMoney(cur.RoundBet + betAmt)
			cur.TotalBet = roundMoney(cur.TotalBet + betAmt)
			*pot = roundMoney(*pot + betAmt)
			if cur.RoundBet > *currentBet {
				*currentBet = cur.RoundBet
				for k := range players {
					if k != *currentTurn && !players[k].Folded && !players[k].AllIn {
						players[k].HasActed = false
					}
				}
			}
			if cur.Chips <= 0 {
				cur.AllIn = true
				cur.LastAction = "all-in"
			} else {
				cur.LastAction = "raise"
			}
		} else {
			cur.LastAction = "check"
		}
	} else {
		potRatio := botToCall / math.Max(cur.Chips, 1)
		shouldCall := botToCall <= bb || strength >= 0.42 || (potRatio <= 0.2 && rnd < 0.68)
		shouldRaise := strength >= 0.72 && rnd < 0.35 && cur.Chips > botToCall+*minRaise

		if shouldRaise {
			raiseAmt := math.Min(cur.Chips, roundMoney(botToCall+*minRaise))
			cur.Chips = roundMoney(cur.Chips - raiseAmt)
			cur.RoundBet = roundMoney(cur.RoundBet + raiseAmt)
			cur.TotalBet = roundMoney(cur.TotalBet + raiseAmt)
			*pot = roundMoney(*pot + raiseAmt)
			if cur.RoundBet > *currentBet {
				diff := roundMoney(cur.RoundBet - *currentBet)
				if diff > *minRaise {
					*minRaise = diff
				}
				*currentBet = cur.RoundBet
				for k := range players {
					if k != *currentTurn && !players[k].Folded && !players[k].AllIn {
						players[k].HasActed = false
					}
				}
			}
			if cur.Chips <= 0 {
				cur.AllIn = true
				cur.LastAction = "all-in"
			} else {
				cur.LastAction = "raise"
			}
		} else if shouldCall {
			callAmt := math.Min(cur.Chips, botToCall)
			cur.Chips = roundMoney(cur.Chips - callAmt)
			cur.RoundBet = roundMoney(cur.RoundBet + callAmt)
			cur.TotalBet = roundMoney(cur.TotalBet + callAmt)
			*pot = roundMoney(*pot + callAmt)
			if cur.Chips <= 0 {
				cur.AllIn = true
				cur.LastAction = "all-in"
			} else {
				cur.LastAction = "call"
			}
		} else {
			cur.Folded = true
			cur.LastAction = "fold"
		}
	}
	cur.HasActed = true
	return stepBot
}

// runBotTurns прокручивает ботов до живого игрока. Для локальной комнаты клиент вызывает stepOnce по одному шагу.
func runBotTurns(
	status *string,
	stage *string,
	currentTurn *int,
	dealerPos int,
	bb float64,
	pot *float64,
	currentBet *float64,
	minRaise *float64,
	deck *[]Card,
	community *[]Card,
	players []PokerPlayer,
	winners *[]WinnerInfo,
	_ bool,
) {
	for step := 0; step < 120; step++ {
		kind := stepOnce(status, stage, currentTurn, dealerPos, bb, pot, currentBet, minRaise, deck, community, players, winners)
		if kind == stepHuman || kind == stepNone || kind == stepShowdown {
			return
		}
	}
}

// Act обрабатывает ход игрока и сразу прокручивает ходы ботов.
func Act(ctx context.Context, pool *pgxpool.Pool, userID int, roomID int64, action string, amount float64) (*PokerRoomDTO, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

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
		deckBytes      []byte
		communityBytes []byte
		playersBytes   []byte
		sidePotsBytes  []byte
		winnersBytes   []byte
		settlementBytes []byte
	)

	err = tx.QueryRow(ctx, `
SELECT id, code, room_type, status, buy_in, small_blind, big_blind, bot_count,
       dealer_pos, current_turn, stage, pot, current_bet, min_raise,
       deck_json, community_json, players_json, side_pots_json, winners_json,
       settlements_json
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(
		&id, &code, &roomType, &status, &buyIn, &sb, &bb, &botCount,
		&dealerPos, &currentTurn, &stage, &pot, &currentBet, &minRaise,
		&deckBytes, &communityBytes, &playersBytes, &sidePotsBytes, &winnersBytes,
		&settlementBytes,
	)
	if err != nil {
		return nil, err
	}

	if status != "playing" || stage == "showdown" || stage == "finished" {
		return nil, errors.New("Hand already finished")
	}

	var deck []Card
	var community []Card
	var players []PokerPlayer
	var sidePots []SidePot
	var winners []WinnerInfo
	var settlements []SessionSettlement

	_ = json.Unmarshal(deckBytes, &deck)
	_ = json.Unmarshal(communityBytes, &community)
	_ = json.Unmarshal(playersBytes, &players)
	_ = json.Unmarshal(sidePotsBytes, &sidePots)
	_ = json.Unmarshal(winnersBytes, &winners)
	_ = json.Unmarshal(settlementBytes, &settlements)

	if currentTurn < 0 || currentTurn >= len(players) || players[currentTurn].UserID != userID {
		return nil, errors.New("Not your turn")
	}

	p := &players[currentTurn]
	if p.Folded || p.AllIn {
		return nil, errors.New("Action unavailable")
	}
	toCall := roundMoney(currentBet - p.RoundBet)
	if toCall < 0 {
		toCall = 0
	}
	if p.HasActed && toCall <= 0 {
		return nil, errors.New("Action already submitted")
	}

	var undoBytes []byte
	var undoUntil *time.Time
	setUndo := false
	if roomType == "local" {
		if action == "fold" {
			snap := roomUndo{
				Status: status, Stage: stage, DealerPos: dealerPos, CurrentTurn: currentTurn,
				Pot: pot, CurrentBet: currentBet, MinRaise: minRaise,
				Deck: deck, Community: community, Players: append([]PokerPlayer(nil), players...),
				SidePots: sidePots, Winners: winners, Settlements: settlements,
			}
			undoBytes, _ = json.Marshal(snap)
			until := time.Now().Add(time.Minute)
			undoUntil = &until
			setUndo = true
		} else {
			setUndo = true // сбрасываем прошлый undo при новом действии игрока
		}
	}

	switch action {
	case "fold":
		p.Folded = true
		p.HasActed = true
		p.LastAction = "fold"
	case "check":
		if toCall > 0 {
			return nil, errors.New("Cannot check when facing a bet")
		}
		p.HasActed = true
		p.LastAction = "check"
	case "call":
		callAmt := math.Min(p.Chips, toCall)
		p.Chips = roundMoney(p.Chips - callAmt)
		p.RoundBet = roundMoney(p.RoundBet + callAmt)
		p.TotalBet = roundMoney(p.TotalBet + callAmt)
		pot = roundMoney(pot + callAmt)
		if p.Chips <= 0 {
			p.AllIn = true
			p.LastAction = "all-in"
		} else {
			p.LastAction = "call"
		}
		p.HasActed = true
	case "raise", "bet":
		if amount <= 0 {
			amount = toCall + minRaise
		}
		amount = roundMoney(amount)
		if amount < toCall+minRaise && amount < p.Chips {
			amount = math.Min(p.Chips, toCall+minRaise)
		}
		totalNeeded := amount
		if totalNeeded > p.Chips {
			totalNeeded = p.Chips
		}
		p.Chips = roundMoney(p.Chips - totalNeeded)
		p.RoundBet = roundMoney(p.RoundBet + totalNeeded)
		p.TotalBet = roundMoney(p.TotalBet + totalNeeded)
		pot = roundMoney(pot + totalNeeded)

		if p.RoundBet > currentBet {
			diff := roundMoney(p.RoundBet - currentBet)
			if diff > minRaise {
				minRaise = diff
			}
			currentBet = p.RoundBet
			for i := range players {
				if i != currentTurn && !players[i].Folded && !players[i].AllIn {
					players[i].HasActed = false
				}
			}
		}

		if p.Chips <= 0 {
			p.AllIn = true
			p.LastAction = "all-in"
		} else {
			p.LastAction = "raise"
		}
		p.HasActed = true
	case "allin":
		allInAmt := p.Chips
		p.Chips = 0
		p.RoundBet = roundMoney(p.RoundBet + allInAmt)
		p.TotalBet = roundMoney(p.TotalBet + allInAmt)
		pot = roundMoney(pot + allInAmt)
		p.AllIn = true
		p.LastAction = "all-in"
		p.HasActed = true

		if p.RoundBet > currentBet {
			diff := roundMoney(p.RoundBet - currentBet)
			if diff > minRaise {
				minRaise = diff
			}
			currentBet = p.RoundBet
			for i := range players {
				if i != currentTurn && !players[i].Folded && !players[i].AllIn {
					players[i].HasActed = false
				}
			}
		}
	default:
		return nil, errors.New("Unknown action")
	}

	if roomType != "local" {
		before := status
		runBotTurns(&status, &stage, &currentTurn, dealerPos, bb, &pot, &currentBet, &minRaise, &deck, &community, players, &winners, true)
		if before != "finished" && status == "finished" {
			settlements = bookShowdown(settlements, players, buyIn)
		}
	} else {
		// In local mode, advance the turn highlight to the next active seat right away
		// while letting the client pace each bot step via /poker/step.
		activeNonFolded := 0
		for _, pl := range players {
			if !pl.Folded {
				activeNonFolded++
			}
		}
		if activeNonFolded > 1 && !isStreetComplete(players, currentBet) {
			currentTurn = getNextActiveSeat(players, currentTurn)
		}
	}

	if err := persistRoom(ctx, tx, roomID, status, currentTurn, stage, pot, currentBet, minRaise, deck, community, players, sidePots, winners, settlements, setUndo, undoBytes, undoUntil); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return GetRoomState(ctx, pool, roomID, userID)
}

func persistRoom(
	ctx context.Context,
	tx pgx.Tx,
	roomID int64,
	status string,
	currentTurn int,
	stage string,
	pot, currentBet, minRaise float64,
	deck, community []Card,
	players []PokerPlayer,
	sidePots []SidePot,
	winners []WinnerInfo,
	settlements []SessionSettlement,
	setUndo bool,
	undoBytes []byte,
	undoUntil *time.Time,
) error {
	deckBytes, _ := json.Marshal(deck)
	commBytes, _ := json.Marshal(community)
	playersBytes, _ := json.Marshal(players)
	sidePotsBytes, _ := json.Marshal(sidePots)
	winnersBytes, _ := json.Marshal(winners)
	if settlements == nil {
		settlements = []SessionSettlement{}
	}
	settlementBytes, _ := json.Marshal(settlements)

	if setUndo {
		_, err := tx.Exec(ctx, `
UPDATE poker_rooms
SET status = $1, current_turn = $2, stage = $3, pot = $4, current_bet = $5, min_raise = $6,
    deck_json = $7, community_json = $8, players_json = $9, side_pots_json = $10,
    winners_json = $11, settlements_json = $12, undo_json = $13, undo_until = $14,
    revision = revision + 1, updated_at = now()
WHERE id = $15;`,
			status, currentTurn, stage, pot, currentBet, minRaise,
			deckBytes, commBytes, playersBytes, sidePotsBytes,
			winnersBytes, settlementBytes, undoBytes, undoUntil, roomID,
		)
		return err
	}

	_, err := tx.Exec(ctx, `
UPDATE poker_rooms
SET status = $1, current_turn = $2, stage = $3, pot = $4, current_bet = $5, min_raise = $6,
    deck_json = $7, community_json = $8, players_json = $9, side_pots_json = $10,
    winners_json = $11, settlements_json = $12,
    revision = revision + 1, updated_at = now()
WHERE id = $13;`,
		status, currentTurn, stage, pot, currentBet, minRaise,
		deckBytes, commBytes, playersBytes, sidePotsBytes,
		winnersBytes, settlementBytes, roomID,
	)
	return err
}

func stepKindName(k stepKind) string {
	switch k {
	case stepBot:
		return "bot"
	case stepStreet:
		return "street"
	case stepShowdown:
		return "showdown"
	case stepHuman:
		return "human"
	case stepMoved:
		return "moved"
	default:
		return "none"
	}
}

// StepRoom двигает локальный стол ровно на один видимый шаг (1 ход бота, смена улицы или шоудаун).
func StepRoom(ctx context.Context, pool *pgxpool.Pool, userID int, roomID int64) (*PokerRoomDTO, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var (
		id              int64
		roomType        string
		status          string
		buyIn           float64
		bb              float64
		dealerPos       int
		currentTurn     int
		stage           string
		pot             float64
		currentBet      float64
		minRaise        float64
		deckBytes       []byte
		communityBytes  []byte
		playersBytes    []byte
		sidePotsBytes   []byte
		winnersBytes    []byte
		settlementBytes []byte
	)

	err = tx.QueryRow(ctx, `
SELECT id, room_type, status, buy_in, big_blind,
       dealer_pos, current_turn, stage, pot, current_bet, min_raise,
       deck_json, community_json, players_json, side_pots_json, winners_json,
       settlements_json
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(
		&id, &roomType, &status, &buyIn, &bb,
		&dealerPos, &currentTurn, &stage, &pot, &currentBet, &minRaise,
		&deckBytes, &communityBytes, &playersBytes, &sidePotsBytes, &winnersBytes,
		&settlementBytes,
	)
	if err != nil {
		return nil, err
	}

	if roomType != "local" || status != "playing" || stage == "showdown" || stage == "finished" {
		_ = tx.Commit(ctx)
		dto, err := GetRoomState(ctx, pool, roomID, userID)
		if dto != nil {
			dto.LastStep = "none"
		}
		return dto, err
	}

	var deck []Card
	var community []Card
	var players []PokerPlayer
	var sidePots []SidePot
	var winners []WinnerInfo
	var settlements []SessionSettlement

	_ = json.Unmarshal(deckBytes, &deck)
	_ = json.Unmarshal(communityBytes, &community)
	_ = json.Unmarshal(playersBytes, &players)
	_ = json.Unmarshal(sidePotsBytes, &sidePots)
	_ = json.Unmarshal(winnersBytes, &winners)
	_ = json.Unmarshal(settlementBytes, &settlements)

	before := status
	kind := stepNone
	for i := 0; i < 12; i++ {
		kind = stepOnce(&status, &stage, &currentTurn, dealerPos, bb, &pot, &currentBet, &minRaise, &deck, &community, players, &winners)
		if kind != stepMoved {
			break
		}
	}

	if before != "finished" && status == "finished" {
		settlements = bookShowdown(settlements, players, buyIn)
	}

	// Сохраняем undo_json / undo_until нетронутыми (setUndo = false), чтобы игрок мог откатить фолд в течение минуты.
	if err := persistRoom(ctx, tx, roomID, status, currentTurn, stage, pot, currentBet, minRaise, deck, community, players, sidePots, winners, settlements, false, nil, nil); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	dto, err := GetRoomState(ctx, pool, roomID, userID)
	if dto != nil {
		dto.LastStep = stepKindName(kind)
	}
	return dto, err
}

// UndoFold откатывает последний фолд игрока в локальном лобби в течение 1 минуты.
func UndoFold(ctx context.Context, pool *pgxpool.Pool, userID int, roomID int64) (*PokerRoomDTO, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var (
		roomType  string
		undoBytes []byte
		undoUntil *time.Time
	)
	err = tx.QueryRow(ctx, `
SELECT room_type, undo_json, undo_until
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(&roomType, &undoBytes, &undoUntil)
	if err != nil {
		return nil, err
	}

	if roomType != "local" {
		return nil, errors.New("Undo is only available in local lobby")
	}
	if len(undoBytes) == 0 || undoUntil == nil || !time.Now().Before(*undoUntil) {
		return nil, errors.New("Undo window expired")
	}

	var snap roomUndo
	if err := json.Unmarshal(undoBytes, &snap); err != nil {
		return nil, errors.New("Failed to restore hand state")
	}

	if err := persistRoom(ctx, tx, roomID, snap.Status, snap.CurrentTurn, snap.Stage, snap.Pot, snap.CurrentBet, snap.MinRaise, snap.Deck, snap.Community, snap.Players, snap.SidePots, snap.Winners, snap.Settlements, true, nil, nil); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	dto, err := GetRoomState(ctx, pool, roomID, userID)
	if dto != nil {
		dto.LastStep = "undo"
	}
	return dto, err
}

// LeaveRoom возвращает оставшиеся фишки игрока (p.Chips) обратно на его основной баланс
// и фиксирует итоговый результат сессии в settlements_json для корректной истории.
func LeaveRoom(ctx context.Context, pool *pgxpool.Pool, userID int, roomID int64) (float64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var (
		roomType        string
		status          string
		buyIn           float64
		playersBytes    []byte
		settlementBytes []byte
	)
	err = tx.QueryRow(ctx, `
SELECT room_type, status, buy_in, players_json, settlements_json
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(&roomType, &status, &buyIn, &playersBytes, &settlementBytes)
	if err != nil {
		return 0, err
	}

	var players []PokerPlayer
	var settlements []SessionSettlement
	_ = json.Unmarshal(playersBytes, &players)
	_ = json.Unmarshal(settlementBytes, &settlements)

	refund := 0.0
	found := false
	remaining := make([]PokerPlayer, 0, len(players))
	for _, p := range players {
		if p.UserID == userID {
			refund = roundMoney(p.Chips)
			found = true
			continue
		}
		remaining = append(remaining, p)
	}

	if !found {
		return 0, nil
	}

	if refund > 0 {
		funding, err := bankcards_sql.ResolveFundingSource(ctx, tx, userID)
		if err != nil {
			return 0, err
		}
		if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, refund); err != nil {
			return 0, err
		}
	}

	settlements = touchSettlement(settlements, userID, refund, buyIn, false, true)

	newStatus := status
	realLeft := 0
	for _, p := range remaining {
		if !p.IsBot && p.UserID > 0 {
			realLeft++
		}
	}
	if roomType == "local" || realLeft == 0 {
		newStatus = "finished"
	}

	updatedBytes, _ := json.Marshal(remaining)
	updatedSettlements, _ := json.Marshal(settlements)
	_, err = tx.Exec(ctx, `
UPDATE poker_rooms
SET status = $1, players_json = $2, settlements_json = $3,
    undo_json = NULL, undo_until = NULL, updated_at = now()
WHERE id = $4;`, newStatus, updatedBytes, updatedSettlements, roomID)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return refund, nil
}
