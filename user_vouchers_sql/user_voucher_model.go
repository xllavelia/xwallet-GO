package user_vouchers_sql

import (
	"encoding/json"
	"time"
)

type UserVoucher struct {
	ID              int
	UserID          int
	VoucherType     string
	Tier            string
	Status          string
	LimitAmount     *float64
	UsedAmount      float64
	DurationSeconds *int
	ActivatedAt     *time.Time
	CreditAmount    *float64
	Source          string
	SerialCode      *string
	ExpiresAt       *time.Time
	Meta            json.RawMessage
	CreatedAt       time.Time
}

type VoucherGift struct {
	ID              int        `json:"id"`
	UserID          int        `json:"-"`
	Tier            string     `json:"tier"`
	Source          string     `json:"source"`
	Title           string     `json:"title"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"createdAt"`
	OpenedAt        *time.Time `json:"openedAt,omitempty"`
	ResultVoucherID *int       `json:"resultVoucherId,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
}

type VoucherStats struct {
	TotalClaimed    int     `json:"totalClaimed"`
	TotalValueUSD   float64 `json:"totalValueUsd"`
	ActiveBenefits  int     `json:"activeBenefits"`
	SealedGifts     int     `json:"sealedGifts"`
	AvailableCount  int     `json:"availableCount"`
	CompensatedUSD  float64 `json:"compensatedUsd"`
}
