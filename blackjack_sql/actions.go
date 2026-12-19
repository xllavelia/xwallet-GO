package blackjack_sql

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xwallet-server/bankcards_sql"
)

type HandDTO struct {
	Cards        []Card  `json:"cards"`
	Score        int     `json:"score"`
	Soft         bool    `json:"soft"`
	Bet          float64 `json:"bet"`
	Doubled      bool    `json:"doubled"`
	Surrendered  bool    `json:"surrendered"`
	Stood        bool    `json:"stood"`
	IsSplit      bool    `json:"isSplit"`
	Status       string  `json:"status"`
	Payout       float64 `json:"payout"`
	Net          float64 `json:"net"`
	CanHit       bool    `json:"canHit"`
	CanStand     bool    `json:"canStand"`
	CanDouble    bool    `json:"canDouble"`
	CanSplit     bool    `json:"canSplit"`
	CanSurrender bool    `json:"canSurrender"`
}

type DealerDTO struct {
	Cards        []Card `json:"cards"`
	Score        int    `json:"score"`
	Soft         bool   `json:"soft"`
	HoleRevealed bool   `json:"holeRevealed"`
}

type RoundDTO struct {
	ID           int64     `json:"id"`
	Status       string    `json:"status"` // "playing" | "finished"
	ActiveHand   int       `json:"activeHand"`
	ShoeCount    int       `json:"shoeCount"`
	Dealer       DealerDTO `json:"dealer"`
	Hands        []HandDTO `json:"hands"`
	TotalWagered float64   `json:"totalWagered"`
	TotalPayout  float64   `json:"totalPayout"`
	Net          float64   `json:"net"`
	FundingKind  string    `json:"fundingKind"`
	CreatedAt    time.Time `json:"createdAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
}

type UserStats struct {
	Rounds      int     `json:"rounds"`
	Wins        int     `json:"wins"`
	Losses      int     `json:"losses"`
	Pushes      int     `json:"pushes"`
	Blackjacks  int     `json:"blackjacks"`
	WinRate     float64 `json:"winRate"`
	TotalProfit float64 `json:"totalProfit"`
	MaxWin      float64 `json:"maxWin"`
}

type StateDTO struct {
	Round  *RoundDTO `json:"round"`
	Stats  UserStats `json:"stats"`
	MinBet float64   `json:"minBet"`
	MaxBet float64   `json:"maxBet"`
}

func buildRoundDTO(
	id int64,
	status string,
	activeHand int,
	shoeCount int,
	dealerCards []Card,
	holeRevealed bool,
	hands []Hand,
	totalWagered float64,
	totalPayout float64,
	fundingKind string,
	createdAt time.Time,
	finishedAt *time.Time,
) *RoundDTO {
	visibleDealer := make([]Card, 0, len(dealerCards))
	if holeRevealed {
		visibleDealer = append(visibleDealer, dealerCards...)
	} else if len(dealerCards) > 0 {
		// Скрытая карта не уходит на клиент до вскрытия.
		visibleDealer = append(visibleDealer, dealerCards[0])
	}
	dScore, dSoft := HandScore(visibleDealer)

	handDTOs := make([]HandDTO, len(hands))
	for i, h := range hands {
		score, soft := HandScore(h.Cards)
		isCurrent := status == "playing" && i == activeHand
		handDTOs[i] = HandDTO{
			Cards:        h.Cards,
			Score:        score,
			Soft:         soft,
			Bet:          roundMoney(h.Bet),
			Doubled:      h.Doubled,
			Surrendered:  h.Surrendered,
			Stood:        h.Stood,
			IsSplit:      h.IsSplit,
			Status:       h.Status,
			Payout:       roundMoney(h.Payout),
			Net:          roundMoney(h.Net),
			CanHit:       isCurrent && CanHit(h),
			CanStand:     isCurrent && CanStand(h),
			CanDouble:    isCurrent && CanDouble(h),
			CanSplit:     isCurrent && CanSplit(h, len(hands)),
			CanSurrender: isCurrent && CanSurrender(h, len(hands)),
		}
	}

	return &RoundDTO{
		ID:         id,
		Status:     status,
		ActiveHand: activeHand,
		ShoeCount:  shoeCount,
		Dealer: DealerDTO{
			Cards:        visibleDealer,
			Score:        dScore,
			Soft:         dSoft,
			HoleRevealed: holeRevealed,
		},
		Hands:        handDTOs,
		TotalWagered: roundMoney(totalWagered),
		TotalPayout:  roundMoney(totalPayout),
		Net:          roundMoney(totalPayout - totalWagered),
		FundingKind:  fundingKind,
		CreatedAt:    createdAt,
		FinishedAt:   finishedAt,
	}
}

func getUserStats(ctx context.Context, pool *pgxpool.Pool, userID int) (UserStats, error) {
	var s UserStats
	rows, err := pool.Query(ctx, `
SELECT total_wagered, total_payout, hands_json
FROM blackjack_rounds
WHERE user_id = $1 AND status = 'finished'
ORDER BY id DESC
LIMIT 500;`, userID)
	if err != nil {
		return s, err
	}
	defer rows.Close()

	for rows.Next() {
		var wagered, payout float64
		var handsRaw []byte
		if err := rows.Scan(&wagered, &payout, &handsRaw); err != nil {
			return s, err
		}
		s.Rounds++
		net := roundMoney(payout - wagered)
		s.TotalProfit = roundMoney(s.TotalProfit + net)
		if net > s.MaxWin {
			s.MaxWin = net
		}
		if net > 0 {
			s.Wins++
		} else if net < 0 {
			s.Losses++
		} else {
			s.Pushes++
		}
		var hands []Hand
		if err := json.Unmarshal(handsRaw, &hands); err == nil {
			for _, h := range hands {
				if h.Status == "blackjack" {
					s.Blackjacks++
				}
			}
		}
	}
	if s.Rounds > 0 {
		s.WinRate = math.Round((float64(s.Wins)/float64(s.Rounds))*1000) / 10
	}
	return s, rows.Err()
}

func loadLatestRound(ctx context.Context, pool *pgxpool.Pool, userID int) (*RoundDTO, error) {
	var (
		id           int64
		status       string
		activeHand   int
		shoeRaw      []byte
		dealerRaw    []byte
		holeRevealed bool
		handsRaw     []byte
		fundingKind  string
		totalWagered float64
		totalPayout  float64
		createdAt    time.Time
		finishedAt   *time.Time
	)
	err := pool.QueryRow(ctx, `
SELECT id, status, active_hand, shoe_json, dealer_cards_json, dealer_hole_revealed,
       hands_json, funding_kind, total_wagered, total_payout, created_at, finished_at
FROM blackjack_rounds
WHERE user_id = $1
ORDER BY (status = 'playing') DESC, id DESC
LIMIT 1;`, userID).Scan(
		&id, &status, &activeHand, &shoeRaw, &dealerRaw, &holeRevealed,
		&handsRaw, &fundingKind, &totalWagered, &totalPayout, &createdAt, &finishedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var shoe []Card
	var dealer []Card
	var hands []Hand
	_ = json.Unmarshal(shoeRaw, &shoe)
	_ = json.Unmarshal(dealerRaw, &dealer)
	_ = json.Unmarshal(handsRaw, &hands)

	return buildRoundDTO(
		id, status, activeHand, len(shoe), dealer, holeRevealed,
		hands, totalWagered, totalPayout, fundingKind, createdAt, finishedAt,
	), nil
}

func BuildState(ctx context.Context, pool *pgxpool.Pool, userID int) (StateDTO, error) {
	round, err := loadLatestRound(ctx, pool, userID)
	if err != nil {
		return StateDTO{}, err
	}
	stats, err := getUserStats(ctx, pool, userID)
	if err != nil {
		return StateDTO{}, err
	}
	return StateDTO{
		Round:  round,
		Stats:  stats,
		MinBet: MinBet,
		MaxBet: MaxBet,
	}, nil
}

func advanceOrSettle(
	ctx context.Context,
	tx pgx.Tx,
	funding bankcards_sql.FundingSource,
	status *string,
	activeHand *int,
	shoe *[]Card,
	dealer *[]Card,
	holeRevealed *bool,
	hands *[]Hand,
	totalPayout *float64,
	finishedAt **time.Time,
) error {
	// Ищем следующую активную руку.
	next := -1
	for i := *activeHand; i < len(*hands); i++ {
		h := &(*hands)[i]
		if h.Status == "playing" && !h.Stood && !h.Surrendered && !h.Doubled && !h.SplitAces {
			score, _ := HandScore(h.Cards)
			if score < 21 {
				next = i
				break
			}
			h.Stood = true
			h.Status = "stand"
		}
	}
	if next >= 0 {
		*activeHand = next
		return nil
	}

	// Проверяем, осталась ли хоть одна рука, которая не сгорела и не сдалась.
	needDealer := false
	for _, h := range *hands {
		if h.Surrendered {
			continue
		}
		score, _ := HandScore(h.Cards)
		if score <= 21 {
			needDealer = true
			break
		}
	}

	*holeRevealed = true
	if needDealer {
		*shoe, *dealer = playDealer(*shoe, *dealer)
	}

	payout := 0.0
	for i := range *hands {
		settleHand(&(*hands)[i], *dealer)
		payout = roundMoney(payout + (*hands)[i].Payout)
	}

	if payout > 0 {
		if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, payout); err != nil {
			return err
		}
	}

	now := time.Now()
	*totalPayout = payout
	*status = "finished"
	*finishedAt = &now
	return nil
}

func Deal(ctx context.Context, pool *pgxpool.Pool, userID int, bet float64) (StateDTO, error) {
	if math.IsNaN(bet) || math.IsInf(bet, 0) {
		return StateDTO{}, errors.New("Invalid bet amount")
	}
	bet = roundMoney(bet)
	if bet < MinBet {
		return StateDTO{}, errors.New("Minimum bet is $1")
	}
	if bet > MaxBet {
		return StateDTO{}, errors.New("Maximum bet exceeded")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return StateDTO{}, err
	}
	defer tx.Rollback(ctx)

	var activeID int64
	err = tx.QueryRow(ctx, `
SELECT id FROM blackjack_rounds
WHERE user_id = $1 AND status = 'playing'
LIMIT 1 FOR UPDATE;`, userID).Scan(&activeID)
	if err == nil {
		return StateDTO{}, errors.New("Finish your current round first")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return StateDTO{}, err
	}

	funding, err := bankcards_sql.ResolveFundingSource(ctx, tx, userID)
	if err != nil {
		return StateDTO{}, err
	}
	if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, -bet); err != nil {
		if errors.Is(err, bankcards_sql.ErrInsufficientFunds) {
			return StateDTO{}, errors.New("Insufficient balance")
		}
		return StateDTO{}, err
	}

	shoe, err := NewShuffledShoe(ShoeDecks)
	if err != nil {
		return StateDTO{}, err
	}

	var p1, d1, p2, d2 Card
	p1, shoe = drawCard(shoe)
	d1, shoe = drawCard(shoe)
	p2, shoe = drawCard(shoe)
	d2, shoe = drawCard(shoe)

	dealer := []Card{d1, d2}
	hands := []Hand{{
		Cards:  []Card{p1, p2},
		Bet:    bet,
		Status: "playing",
	}}
	status := "playing"
	activeHand := 0
	holeRevealed := false
	totalWagered := bet
	totalPayout := 0.0
	var finishedAt *time.Time

	playerBJ := IsBlackjack(hands[0].Cards)
	dealerBJ := IsBlackjack(dealer)
	if playerBJ || dealerBJ {
		holeRevealed = true
		settleHand(&hands[0], dealer)
		totalPayout = hands[0].Payout
		if totalPayout > 0 {
			if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, totalPayout); err != nil {
				return StateDTO{}, err
			}
		}
		now := time.Now()
		status = "finished"
		finishedAt = &now
	}

	shoeRaw, _ := json.Marshal(shoe)
	dealerRaw, _ := json.Marshal(dealer)
	handsRaw, _ := json.Marshal(hands)

	var id int64
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
INSERT INTO blackjack_rounds (
	user_id, status, active_hand, shoe_json, dealer_cards_json,
	dealer_hole_revealed, hands_json, funding_kind, funding_card_id,
	total_wagered, total_payout, finished_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
RETURNING id, created_at;`,
		userID, status, activeHand, shoeRaw, dealerRaw,
		holeRevealed, handsRaw, funding.Kind, funding.CardID,
		totalWagered, totalPayout, finishedAt,
	).Scan(&id, &createdAt)
	if err != nil {
		return StateDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return StateDTO{}, err
	}

	stats, _ := getUserStats(ctx, pool, userID)
	return StateDTO{
		Round: buildRoundDTO(
			id, status, activeHand, len(shoe), dealer, holeRevealed,
			hands, totalWagered, totalPayout, funding.Kind, createdAt, finishedAt,
		),
		Stats:  stats,
		MinBet: MinBet,
		MaxBet: MaxBet,
	}, nil
}

func Act(ctx context.Context, pool *pgxpool.Pool, userID int, roundID int64, action string) (StateDTO, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return StateDTO{}, err
	}
	defer tx.Rollback(ctx)

	var (
		status        string
		activeHand    int
		shoeRaw       []byte
		dealerRaw     []byte
		holeRevealed  bool
		handsRaw      []byte
		fundingKind   string
		fundingCardID int
		totalWagered  float64
		totalPayout   float64
		createdAt     time.Time
		finishedAt    *time.Time
	)
	err = tx.QueryRow(ctx, `
SELECT status, active_hand, shoe_json, dealer_cards_json, dealer_hole_revealed,
       hands_json, funding_kind, funding_card_id, total_wagered, total_payout,
       created_at, finished_at
FROM blackjack_rounds
WHERE id = $1 AND user_id = $2
FOR UPDATE;`, roundID, userID).Scan(
		&status, &activeHand, &shoeRaw, &dealerRaw, &holeRevealed,
		&handsRaw, &fundingKind, &fundingCardID, &totalWagered, &totalPayout,
		&createdAt, &finishedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return StateDTO{}, errors.New("Round not found")
		}
		return StateDTO{}, err
	}
	if status != "playing" {
		return StateDTO{}, errors.New("Round already finished")
	}

	var shoe []Card
	var dealer []Card
	var hands []Hand
	if err := json.Unmarshal(shoeRaw, &shoe); err != nil {
		return StateDTO{}, err
	}
	if err := json.Unmarshal(dealerRaw, &dealer); err != nil {
		return StateDTO{}, err
	}
	if err := json.Unmarshal(handsRaw, &hands); err != nil {
		return StateDTO{}, err
	}
	if activeHand < 0 || activeHand >= len(hands) {
		return StateDTO{}, errors.New("Invalid active hand")
	}

	funding := bankcards_sql.FundingSource{
		Kind:   fundingKind,
		CardID: fundingCardID,
		UserID: userID,
	}
	h := &hands[activeHand]

	switch action {
	case "hit":
		if !CanHit(*h) {
			return StateDTO{}, errors.New("Cannot hit on this hand")
		}
		var c Card
		c, shoe = drawCard(shoe)
		h.Cards = append(h.Cards, c)
		score, _ := HandScore(h.Cards)
		if score > 21 {
			h.Status = "bust"
			h.Stood = true
			activeHand++
		} else if score == 21 {
			h.Status = "stand"
			h.Stood = true
			activeHand++
		}

	case "stand":
		if !CanStand(*h) {
			return StateDTO{}, errors.New("Cannot stand on this hand")
		}
		h.Status = "stand"
		h.Stood = true
		activeHand++

	case "double":
		if !CanDouble(*h) {
			return StateDTO{}, errors.New("Double down unavailable")
		}
		extra := roundMoney(h.Bet)
		if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, -extra); err != nil {
			if errors.Is(err, bankcards_sql.ErrInsufficientFunds) {
				return StateDTO{}, errors.New("Insufficient funds to double")
			}
			return StateDTO{}, err
		}
		totalWagered = roundMoney(totalWagered + extra)
		h.Bet = roundMoney(h.Bet + extra)
		h.Doubled = true
		var c Card
		c, shoe = drawCard(shoe)
		h.Cards = append(h.Cards, c)
		score, _ := HandScore(h.Cards)
		if score > 21 {
			h.Status = "bust"
		} else {
			h.Status = "stand"
		}
		h.Stood = true
		activeHand++

	case "split":
		if !CanSplit(*h, len(hands)) {
			return StateDTO{}, errors.New("Split unavailable")
		}
		extra := roundMoney(h.Bet)
		if err := bankcards_sql.AdjustFundingBalance(ctx, tx, funding, -extra); err != nil {
			if errors.Is(err, bankcards_sql.ErrInsufficientFunds) {
				return StateDTO{}, errors.New("Insufficient funds to split")
			}
			return StateDTO{}, err
		}
		totalWagered = roundMoney(totalWagered + extra)
		isAces := h.Cards[0].Rank == "A" && h.Cards[1].Rank == "A"

		var c1, c2 Card
		c1, shoe = drawCard(shoe)
		c2, shoe = drawCard(shoe)

		hand1 := Hand{
			Cards:     []Card{h.Cards[0], c1},
			Bet:       extra,
			IsSplit:   true,
			SplitAces: isAces,
			Stood:     isAces,
			Status:    "playing",
		}
		hand2 := Hand{
			Cards:     []Card{h.Cards[1], c2},
			Bet:       extra,
			IsSplit:   true,
			SplitAces: isAces,
			Stood:     isAces,
			Status:    "playing",
		}
		if isAces {
			hand1.Status = "stand"
			hand2.Status = "stand"
		}
		hands = []Hand{hand1, hand2}
		activeHand = 0

	case "surrender":
		if !CanSurrender(*h, len(hands)) {
			return StateDTO{}, errors.New("Surrender unavailable")
		}
		h.Surrendered = true
		h.Stood = true
		h.Status = "surrender"
		activeHand++

	default:
		return StateDTO{}, errors.New("Unknown action")
	}

	if err := advanceOrSettle(
		ctx, tx, funding,
		&status, &activeHand, &shoe, &dealer, &holeRevealed,
		&hands, &totalPayout, &finishedAt,
	); err != nil {
		return StateDTO{}, err
	}

	shoeRaw, _ = json.Marshal(shoe)
	dealerRaw, _ = json.Marshal(dealer)
	handsRaw, _ = json.Marshal(hands)

	_, err = tx.Exec(ctx, `
UPDATE blackjack_rounds
SET status = $2,
    active_hand = $3,
    shoe_json = $4,
    dealer_cards_json = $5,
    dealer_hole_revealed = $6,
    hands_json = $7,
    total_wagered = $8,
    total_payout = $9,
    updated_at = now(),
    finished_at = $10
WHERE id = $1;`,
		roundID, status, activeHand, shoeRaw, dealerRaw,
		holeRevealed, handsRaw, totalWagered, totalPayout, finishedAt,
	)
	if err != nil {
		return StateDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return StateDTO{}, err
	}

	stats, _ := getUserStats(ctx, pool, userID)
	return StateDTO{
		Round: buildRoundDTO(
			roundID, status, activeHand, len(shoe), dealer, holeRevealed,
			hands, totalWagered, totalPayout, fundingKind, createdAt, finishedAt,
		),
		Stats:  stats,
		MinBet: MinBet,
		MaxBet: MaxBet,
	}, nil
}

