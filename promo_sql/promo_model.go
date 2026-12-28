package promo_sql

import "time"

type PromoCode struct {
	ID                 int        `json:"id"`
	Code               string     `json:"code"`
	RewardType         string     `json:"rewardType"`
	RewardValue        float64    `json:"rewardValue"`
	RewardDurationDays *int       `json:"rewardDurationDays"`
	MaxUses            *int       `json:"maxUses"`
	UsedCount          int        `json:"usedCount"`
	IsActive           bool       `json:"isActive"`
	ExpiresAt          *time.Time `json:"expiresAt"`
	RequireXId         bool       `json:"requireXId"`
	RequirePrime       bool       `json:"requirePrime"`
	OnlyNewUsers       bool       `json:"onlyNewUsers"`
	MinTrades          int        `json:"minTrades"`
	CreatedAt          time.Time  `json:"createdAt"`
}
