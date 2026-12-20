package poker_sql

import (
	"crypto/rand"
	"math/big"
	"sort"
)

// Card represents a playing card compatible with xavero system
type Card struct {
	Rank string `json:"rank"`
	Suit string `json:"suit"`
}

var (
	allSuits = []string{"spades", "hearts", "diamonds", "clubs"}
	allRanks = []string{"2", "3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K", "A"}
)

func rankToValue(rank string) int {
	switch rank {
	case "2":
		return 2
	case "3":
		return 3
	case "4":
		return 4
	case "5":
		return 5
	case "6":
		return 6
	case "7":
		return 7
	case "8":
		return 8
	case "9":
		return 9
	case "10":
		return 10
	case "J":
		return 11
	case "Q":
		return 12
	case "K":
		return 13
	case "A":
		return 14
	default:
		return 0
	}
}

// HandRank category (10 Poker Combos)
const (
	HighCard      = 1
	OnePair       = 2
	TwoPair       = 3
	ThreeOfAKind  = 4
	Straight      = 5
	Flush         = 6
	FullHouse     = 7
	FourOfAKind   = 8
	StraightFlush = 9
	RoyalFlush    = 10
)

var HandRankNames = map[int]string{
	1:  "High Card",
	2:  "One Pair",
	3:  "Two Pair",
	4:  "Three of a Kind",
	5:  "Straight",
	6:  "Flush",
	7:  "Full House",
	8:  "Four of a Kind",
	9:  "Straight Flush",
	10: "Royal Flush",
}

type HandEvaluation struct {
	Category    int    `json:"category"`
	RankName    string `json:"rankName"`
	Score       int64  `json:"score"`       // Canonical numeric comparison score
	Best5       []Card `json:"best5"`       // The 5 cards making up the hand
	Description string `json:"description"` // Short explanation
}

// NewDeck creates and shuffles a standard 52-card deck
func NewDeck() ([]Card, error) {
	deck := make([]Card, 0, 52)
	for _, s := range allSuits {
		for _, r := range allRanks {
			deck = append(deck, Card{Rank: r, Suit: s})
		}
	}
	// Fisher-Yates cryptographically secure shuffle
	for i := len(deck) - 1; i > 0; i-- {
		nBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, err
		}
		j := int(nBig.Int64())
		deck[i], deck[j] = deck[j], deck[i]
	}
	return deck, nil
}

func DrawCard(deck []Card) (Card, []Card) {
	if len(deck) == 0 {
		return Card{}, deck
	}
	return deck[0], deck[1:]
}

// Combinations generates all 5-card combinations from up to 7 cards
func combinations5(cards []Card) [][]Card {
	var result [][]Card
	n := len(cards)
	if n < 5 {
		return result
	}
	for i := 0; i < n-4; i++ {
		for j := i + 1; j < n-3; j++ {
			for k := j + 1; k < n-2; k++ {
				for l := k + 1; l < n-1; l++ {
					for m := l + 1; m < n; m++ {
						result = append(result, []Card{cards[i], cards[j], cards[k], cards[l], cards[m]})
					}
				}
			}
		}
	}
	return result
}

// Evaluate5 evaluates exactly 5 cards and produces a canonical score
func Evaluate5(cards []Card) HandEvaluation {
	if len(cards) != 5 {
		return HandEvaluation{Category: HighCard, RankName: "High Card"}
	}

	// Sort descending by value
	sorted := make([]Card, 5)
	copy(sorted, cards)
	sort.Slice(sorted, func(i, j int) bool {
		return rankToValue(sorted[i].Rank) > rankToValue(sorted[j].Rank)
	})

	vals := make([]int, 5)
	suits := make([]string, 5)
	rankCounts := make(map[int]int)
	suitCounts := make(map[string]int)

	for i, c := range sorted {
		v := rankToValue(c.Rank)
		vals[i] = v
		suits[i] = c.Suit
		rankCounts[v]++
		suitCounts[c.Suit]++
	}

	isFlush := false
	for _, count := range suitCounts {
		if count == 5 {
			isFlush = true
			break
		}
	}

	// Check straight
	isStraight := false
	straightHigh := 0
	if vals[0]-1 == vals[1] && vals[1]-1 == vals[2] && vals[2]-1 == vals[3] && vals[3]-1 == vals[4] {
		isStraight = true
		straightHigh = vals[0]
	} else if vals[0] == 14 && vals[1] == 5 && vals[2] == 4 && vals[3] == 3 && vals[4] == 2 {
		// Ace-low straight (A-2-3-4-5, wheel)
		isStraight = true
		straightHigh = 5
	}

	// Group ranks by frequency
	type freqGroup struct {
		val   int
		count int
	}
	var groups []freqGroup
	for val, count := range rankCounts {
		groups = append(groups, freqGroup{val: val, count: count})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].count != groups[j].count {
			return groups[i].count > groups[j].count
		}
		return groups[i].val > groups[j].val
	})

	cat := HighCard
	var score int64 = 0

	if isFlush && isStraight {
		if straightHigh == 14 {
			cat = RoyalFlush
			score = int64(RoyalFlush)*10000000000 + 14
		} else {
			cat = StraightFlush
			score = int64(StraightFlush)*10000000000 + int64(straightHigh)
		}
	} else if groups[0].count == 4 {
		cat = FourOfAKind
		score = int64(FourOfAKind)*10000000000 + int64(groups[0].val)*1000000 + int64(groups[1].val)
	} else if groups[0].count == 3 && groups[1].count == 2 {
		cat = FullHouse
		score = int64(FullHouse)*10000000000 + int64(groups[0].val)*1000000 + int64(groups[1].val)
	} else if isFlush {
		cat = Flush
		score = int64(Flush) * 10000000000
		for _, v := range vals {
			score = score*15 + int64(v)
		}
	} else if isStraight {
		cat = Straight
		score = int64(Straight)*10000000000 + int64(straightHigh)
	} else if groups[0].count == 3 {
		cat = ThreeOfAKind
		score = int64(ThreeOfAKind)*10000000000 + int64(groups[0].val)*1000000 + int64(groups[1].val)*100 + int64(groups[2].val)
	} else if groups[0].count == 2 && groups[1].count == 2 {
		cat = TwoPair
		score = int64(TwoPair)*10000000000 + int64(groups[0].val)*1000000 + int64(groups[1].val)*10000 + int64(groups[2].val)
	} else if groups[0].count == 2 {
		cat = OnePair
		score = int64(OnePair)*10000000000 + int64(groups[0].val)*10000000
		for i := 1; i < len(groups); i++ {
			score = score*15 + int64(groups[i].val)
		}
	} else {
		cat = HighCard
		score = int64(HighCard) * 10000000000
		for _, v := range vals {
			score = score*15 + int64(v)
		}
	}

	return HandEvaluation{
		Category:    cat,
		RankName:    HandRankNames[cat],
		Score:       score,
		Best5:       sorted,
		Description: HandRankNames[cat],
	}
}

// Evaluate7 evaluates up to 7 cards (2 hole + 5 community) and finds the best 5-card hand
func Evaluate7(cards []Card) HandEvaluation {
	if len(cards) < 5 {
		return HandEvaluation{Category: HighCard, RankName: "High Card", Best5: cards}
	}
	combos := combinations5(cards)
	var best HandEvaluation
	for _, combo := range combos {
		eval := Evaluate5(combo)
		if eval.Score > best.Score {
			best = eval
		}
	}
	return best
}
