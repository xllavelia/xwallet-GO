package user_vouchers_sql

// Единый список допустимых voucher_type для CHECK-констрейнта user_vouchers_type_check.
// Все миграции, пересоздающие этот констрейнт, обязаны использовать этот список,
// иначе добавленные ранее типы (например fee_free, stock_grant, nft_gift, card_design)
// перестанут проходить проверку при следующем старте сервера.
const allowedVoucherTypesSQL = `'fee_discount', 'fee_free',
			'usdt_credit', 'lavx_credit', 'ref_xp_credit',
			'xp_boost', 'fee_boost',
			'custom_free', 'custom_20', 'custom_50',
			'stock_grant', 'nft_gift', 'card_design', 'module_key'`
