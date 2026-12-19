package blackjack_sql

import (
	"crypto/rand"
	"math"
	"math/big"
)

const (
	MinBet    = 1.0
	MaxBet    = 50000.0
	ShoeDecks = 4
)

var (
	allSuits = []string{"spades", "hearts", "diamonds", "clubs"}
	allRanks = []string{"2", "3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K", "A"}
)

type Card struct {
	Rank string `json:"rank"`
	Suit string `json:"suit"`
}

type Hand struct {
	Cards       []Card  `json:"cards"`
	Bet         float64 `json:"bet"`
	Doubled     bool    `json:"doubled"`
	Surrendered bool    `json:"surrendered"`
	Stood       bool    `json:"stood"`
	IsSplit     bool    `json:"isSplit"`
	SplitAces   bool    `json:"splitAces"`
	Status      string  `json:"status"` // "playing" | "stand" | "bust" | "blackjack" | "win" | "lose" | "push" | "surrender"
	Payout      float64 `json:"payout"`
	Net         float64 `json:"net"`
}

func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

func CardValue(rank string) int {
	switch rank {
	case "A":
		return 11
	case "K", "Q", "J", "10":
		return 10
	case "9":
		return 9
	case "8":
		return 8
	case "7":
		return 7
	case "6":
		return 6
	case "5":
		return 5
	case "4":
		return 4
	case "3":
		return 3
	case "2":
		return 2
	default:
		return 0
	}
}

func HandScore(cards []Card) (total int, soft bool) {
	aces := 0
	for _, c := range cards {
		if c.Rank == "A" {
			aces++
			total += 11
		} else {
			total += CardValue(c.Rank)
		}
	}
	for total > 21 && aces > 0 {
		total -= 10
		aces--
	}
	return total, aces > 0
}

func IsBlackjack(cards []Card) bool {
	if len(cards) != 2 {
		return false
	}
	score, _ := HandScore(cards)
	return score == 21
}

func CanHit(h Hand) bool {
	if h.Status != "playing" || h.Stood || h.Surrendered || h.Doubled || h.SplitAces {
		return false
	}
	score, _ := HandScore(h.Cards)
	return score < 21
}

func CanStand(h Hand) bool {
	return h.Status == "playing" && !h.Stood && !h.Surrendered
}

func CanDouble(h Hand) bool {
	if h.Status != "playing" || len(h.Cards) != 2 || h.Doubled || h.Surrendered || h.Stood || h.SplitAces {
		return false
	}
	score, _ := HandScore(h.Cards)
	return score < 21
}

func CanSplit(h Hand, totalHands int) bool {
	if h.Status != "playing" || totalHands >= 2 || len(h.Cards) != 2 || h.Doubled || h.Surrendered || h.Stood || h.IsSplit {
		return false
	}
	return CardValue(h.Cards[0].Rank) == CardValue(h.Cards[1].Rank)
}

func CanSurrender(h Hand, totalHands int) bool {
	if h.Status != "playing" || totalHands != 1 || len(h.Cards) != 2 || h.IsSplit || h.Doubled || h.Surrendered || h.Stood {
		return false
	}
	return true
}

func NewShuffledShoe(decks int) ([]Card, error) {
	if decks <= 0 {
		decks = ShoeDecks
	}
	shoe := make([]Card, 0, decks*52)
	for d := 0; d < decks; d++ {
		for _, s := range allSuits {
			for _, r := range allRanks {
				shoe = append(shoe, Card{Rank: r, Suit: s})
			}
		}
	}
	for i := len(shoe) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, err
		}
		j := int(n.Int64())
		shoe[i], shoe[j] = shoe[j], shoe[i]
	}
	return shoe, nil
}

func drawCard(shoe []Card) (Card, []Card) {
	c := shoe[0]
	return c, shoe[1:]
}

func playDealer(shoe []Card, dealerCards []Card) ([]Card, []Card) {
	for {
		score, _ := HandScore(dealerCards)
		// Стандарт S17: дилер стоит на любых 17 и выше.
		if score >= 17 {
			break
		}
		if len(shoe) == 0 {
			break
		}
		var c Card
		c, shoe = drawCard(shoe)
		dealerCards = append(dealerCards, c)
	}
	return shoe, dealerCards
}

func settleHand(h *Hand, dealerCards []Card) {
	if h.Surrendered {
		h.Status = "surrender"
		h.Payout = roundMoney(h.Bet * 0.5)
		h.Net = roundMoney(h.Payout - h.Bet)
		return
	}
	pScore, _ := HandScore(h.Cards)
	if pScore > 21 {
		h.Status = "bust"
		h.Payout = 0
		h.Net = roundMoney(-h.Bet)
		return
	}
	dScore, _ := HandScore(dealerCards)
	playerBJ := !h.IsSplit && IsBlackjack(h.Cards)
	dealerBJ := IsBlackjack(dealerCards)

	if playerBJ && dealerBJ {
		h.Status = "push"
		h.Payout = roundMoney(h.Bet)
		h.Net = 0
		return
	}
	if playerBJ {
		h.Status = "blackjack"
		h.Payout = roundMoney(h.Bet * 2.5)
		h.Net = roundMoney(h.Payout - h.Bet)
		return
	}
	if dealerBJ {
		h.Status = "lose"
		h.Payout = 0
		h.Net = roundMoney(-h.Bet)
		return
	}
	if dScore > 21 || pScore > dScore {
		h.Status = "win"
		h.Payout = roundMoney(h.Bet * 2.0)
		h.Net = roundMoney(h.Payout - h.Bet)
		return
	}
	if pScore == dScore {
		h.Status = "push"
		h.Payout = roundMoney(h.Bet)
		h.Net = 0
		return
	}
	h.Status = "lose"
	h.Payout = 0
	h.Net = roundMoney(-h.Bet)
}
