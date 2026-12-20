package poker_sql

import "testing"

func TestHandRankOrdering(t *testing.T) {
	hands := []struct {
		name  string
		cards []Card
		cat   int
	}{
		{"HighCard", []Card{{"A", "spades"}, {"K", "hearts"}, {"9", "diamonds"}, {"6", "clubs"}, {"2", "spades"}}, HighCard},
		{"OnePair", []Card{{"2", "spades"}, {"2", "hearts"}, {"5", "diamonds"}, {"4", "clubs"}, {"3", "spades"}}, OnePair},
		{"TwoPair", []Card{{"3", "spades"}, {"3", "hearts"}, {"2", "diamonds"}, {"2", "clubs"}, {"7", "spades"}}, TwoPair},
		{"ThreeOfAKind", []Card{{"4", "spades"}, {"4", "hearts"}, {"4", "diamonds"}, {"6", "clubs"}, {"2", "spades"}}, ThreeOfAKind},
		{"Straight", []Card{{"6", "clubs"}, {"5", "hearts"}, {"4", "spades"}, {"3", "spades"}, {"2", "hearts"}}, Straight},
		{"Flush", []Card{{"A", "diamonds"}, {"9", "diamonds"}, {"7", "diamonds"}, {"4", "diamonds"}, {"2", "diamonds"}}, Flush},
		{"FullHouse", []Card{{"2", "spades"}, {"2", "hearts"}, {"2", "diamonds"}, {"3", "clubs"}, {"3", "spades"}}, FullHouse},
		{"FourOfAKind", []Card{{"2", "spades"}, {"2", "hearts"}, {"2", "diamonds"}, {"2", "clubs"}, {"3", "spades"}}, FourOfAKind},
		{"StraightFlush", []Card{{"6", "hearts"}, {"5", "hearts"}, {"4", "hearts"}, {"3", "hearts"}, {"2", "hearts"}}, StraightFlush},
		{"RoyalFlush", []Card{{"A", "spades"}, {"K", "spades"}, {"Q", "spades"}, {"J", "spades"}, {"10", "spades"}}, RoyalFlush},
	}

	var prevScore int64 = -1
	for _, h := range hands {
		eval := Evaluate5(h.cards)
		if eval.Category != h.cat {
			t.Fatalf("%s: expected category %d, got %d (%s)", h.name, h.cat, eval.Category, eval.RankName)
		}
		if eval.Score <= prevScore {
			t.Fatalf("%s (score %d) did not beat previous hand (score %d)", h.name, eval.Score, prevScore)
		}
		prevScore = eval.Score
	}
}

func TestScreenshotScenario(t *testing.T) {
	board := []Card{
		{Rank: "5", Suit: "hearts"},
		{Rank: "2", Suit: "hearts"},
		{Rank: "4", Suit: "spades"},
		{Rank: "6", Suit: "clubs"},
		{Rank: "Q", Suit: "clubs"},
	}
	hero := append([]Card{{Rank: "3", Suit: "spades"}, {Rank: "5", Suit: "clubs"}}, board...)
	elena := append([]Card{{Rank: "9", Suit: "diamonds"}, {Rank: "7", Suit: "hearts"}}, board...)

	heroEval := Evaluate7(hero)
	elenaEval := Evaluate7(elena)

	if heroEval.Category != Straight {
		t.Fatalf("expected hero Straight, got %s", heroEval.RankName)
	}
	if elenaEval.Category != HighCard {
		t.Fatalf("expected Elena High Card, got %s", elenaEval.RankName)
	}
	if heroEval.Score <= elenaEval.Score {
		t.Fatalf("hero Straight (%d) must beat Elena High Card (%d)", heroEval.Score, elenaEval.Score)
	}
}
