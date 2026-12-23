package battlepass_sql

// bpVoucherGift adds a sealed Light / Medium / Heavy voucher gift on top of existing BP rewards.
func bpVoucherGift(tier string, label string) BPReward {
	return BPReward{
		Kind:    "voucher_gift",
		Label:   label,
		Display: label,
		Voucher: tier,
	}
}

// Voucher gifts are layered ON TOP of existing Battle Pass rewards (never replacing them).
var bpVoucherGiftRewards = map[int]BPLevelRewards{
	4:  {Free: []BPReward{bpVoucherGift("light", "Light Gift")}},
	6:  {Pass: []BPReward{bpVoucherGift("light", "Light Gift")}},
	14: {Free: []BPReward{bpVoucherGift("light", "Light Gift")}},
	15: {Pass: []BPReward{bpVoucherGift("medium", "Medium Gift")}},
	24: {Pass: []BPReward{bpVoucherGift("medium", "Medium Gift")}},
	26: {Free: []BPReward{bpVoucherGift("medium", "Medium Gift")}},
	34: {Pass: []BPReward{bpVoucherGift("heavy", "Heavy Gift")}},
	39: {Free: []BPReward{bpVoucherGift("light", "Light Gift")}},
	42: {Pass: []BPReward{bpVoucherGift("medium", "Medium Gift")}},
	48: {Free: []BPReward{bpVoucherGift("medium", "Medium Gift")}},
	50: {Pass: []BPReward{bpVoucherGift("heavy", "Heavy Gift")}},
}

func init() {
	for level, r := range bpVoucherGiftRewards {
		BPPassRewards[level-1].Free = append(BPPassRewards[level-1].Free, r.Free...)
		BPPassRewards[level-1].Pass = append(BPPassRewards[level-1].Pass, r.Pass...)
	}
}
