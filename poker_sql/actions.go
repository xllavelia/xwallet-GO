package poker_sql

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand"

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

// runBotTurns автоматически прокручивает ходы ботов, пока не наступит ход живого игрока или шоудаун.
// advanceFirst: true — сначала сдвинуть ход/улицу (после хода игрока), false — сразу проверить currentTurn (после раздачи).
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
	advanceFirst bool,
) {
	maxSteps := 120
	for step := 0; step < maxSteps; step++ {
		if *status != "playing" {
			break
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
			break
		}

		if advanceFirst || step > 0 {
			if isStreetComplete(players, *currentBet) {
				if *stage == "river" {
					*stage = "showdown"
					*winners, _ = settleShowdown(players, *community, *pot)
					*status = "finished"
					break
				}
				*deck, *community, *stage = advanceStreet(*deck, *community, *stage)
				*currentBet = 0
				*minRaise = bb
				for i := range players {
					players[i].RoundBet = 0
					players[i].HasActed = false
				}

				canActCount := 0
				for _, pl := range players {
					if !pl.Folded && !pl.AllIn {
						canActCount++
					}
				}
				if canActCount <= 1 {
					for *stage != "river" && *stage != "showdown" {
						*deck, *community, *stage = advanceStreet(*deck, *community, *stage)
					}
					*stage = "showdown"
					*winners, _ = settleShowdown(players, *community, *pot)
					*status = "finished"
					break
				}
				*currentTurn = getNextActiveSeat(players, dealerPos)
			} else if advanceFirst || players[*currentTurn].HasActed || players[*currentTurn].Folded || players[*currentTurn].AllIn {
				*currentTurn = getNextActiveSeat(players, *currentTurn)
			}
		}

		advanceFirst = true

		if *currentTurn < 0 || *currentTurn >= len(players) {
			break
		}
		cur := &players[*currentTurn]
		if cur.Folded || cur.AllIn {
			continue
		}
		if !cur.IsBot {
			// Ход живого игрока
			break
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
	)

	err = tx.QueryRow(ctx, `
SELECT id, code, room_type, status, buy_in, small_blind, big_blind, bot_count,
       dealer_pos, current_turn, stage, pot, current_bet, min_raise,
       deck_json, community_json, players_json, side_pots_json, winners_json
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(
		&id, &code, &roomType, &status, &buyIn, &sb, &bb, &botCount,
		&dealerPos, &currentTurn, &stage, &pot, &currentBet, &minRaise,
		&deckBytes, &communityBytes, &playersBytes, &sidePotsBytes, &winnersBytes,
	)
	if err != nil {
		return nil, err
	}

	if status != "playing" || stage == "showdown" || stage == "finished" {
		return nil, errors.New("Раунд уже завершён")
	}

	var deck []Card
	var community []Card
	var players []PokerPlayer
	var sidePots []SidePot
	var winners []WinnerInfo

	_ = json.Unmarshal(deckBytes, &deck)
	_ = json.Unmarshal(communityBytes, &community)
	_ = json.Unmarshal(playersBytes, &players)
	_ = json.Unmarshal(sidePotsBytes, &sidePots)
	_ = json.Unmarshal(winnersBytes, &winners)

	if currentTurn < 0 || currentTurn >= len(players) || players[currentTurn].UserID != userID {
		return nil, errors.New("Сейчас не ваш ход")
	}

	p := &players[currentTurn]
	toCall := roundMoney(currentBet - p.RoundBet)
	if toCall < 0 {
		toCall = 0
	}

	switch action {
	case "fold":
		p.Folded = true
		p.HasActed = true
		p.LastAction = "fold"
	case "check":
		if toCall > 0 {
			return nil, errors.New("Нельзя сделать чек при наличии ставки")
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
		return nil, errors.New("Неизвестное действие")
	}

	// Запускаем ходы ботов и переходы улиц
	runBotTurns(&status, &stage, &currentTurn, dealerPos, bb, &pot, &currentBet, &minRaise, &deck, &community, players, &winners, true)

	deckBytes, _ = json.Marshal(deck)
	commBytes, _ := json.Marshal(community)
	playersBytes, _ = json.Marshal(players)
	sidePotsBytes, _ = json.Marshal(sidePots)
	winnersBytes, _ = json.Marshal(winners)

	_, err = tx.Exec(ctx, `
UPDATE poker_rooms
SET status = $1, current_turn = $2, stage = $3, pot = $4,
    current_bet = $5, min_raise = $6, deck_json = $7, community_json = $8,
    players_json = $9, side_pots_json = $10, winners_json = $11, updated_at = now()
WHERE id = $12;`,
		status, currentTurn, stage, pot, currentBet, minRaise,
		deckBytes, commBytes, playersBytes, sidePotsBytes, winnersBytes, roomID,
	)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return GetRoomState(ctx, pool, roomID, userID)
}

// LeaveRoom возвращает оставшиеся фишки игрока (p.Chips) обратно на его основной баланс.
func LeaveRoom(ctx context.Context, pool *pgxpool.Pool, userID int, roomID int64) (float64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var (
		roomType     string
		status       string
		playersBytes []byte
	)
	err = tx.QueryRow(ctx, `
SELECT room_type, status, players_json
FROM poker_rooms
WHERE id = $1 FOR UPDATE;`, roomID).Scan(&roomType, &status, &playersBytes)
	if err != nil {
		return 0, err
	}

	var players []PokerPlayer
	_ = json.Unmarshal(playersBytes, &players)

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
	_, err = tx.Exec(ctx, `
UPDATE poker_rooms
SET status = $1, players_json = $2, updated_at = now()
WHERE id = $3;`, newStatus, updatedBytes, roomID)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return refund, nil
}
