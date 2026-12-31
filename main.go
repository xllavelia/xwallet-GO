package main

import (
	"compress/gzip"
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"xwallet-server/admin_http"
	"xwallet-server/announcements_http"
	"xwallet-server/announcements_sql"
	"xwallet-server/auth_http"
	"xwallet-server/bankcards_http"
	"xwallet-server/bankcards_sql"
	"xwallet-server/battlepass_http"
	"xwallet-server/battlepass_sql"
	"xwallet-server/blackjack_http"
	"xwallet-server/blackjack_sql"
	"xwallet-server/card_history_sql"
	"xwallet-server/card_http"
	"xwallet-server/card_sql"
	"xwallet-server/chat_http"
	"xwallet-server/chat_sql"
	"xwallet-server/checks_http"
	"xwallet-server/checks_sql"
	"xwallet-server/commodities_http"
	"xwallet-server/commodities_sql"
	"xwallet-server/commodityoracle"
	"xwallet-server/contacts_http"
	"xwallet-server/contacts_sql"
	"xwallet-server/db_connection"
	"xwallet-server/empire_http"
	"xwallet-server/empire_sql"
	"xwallet-server/flip_engine"
	"xwallet-server/flip_http"
	"xwallet-server/flip_sql"
	"xwallet-server/home_http"
	"xwallet-server/mining_http"
	"xwallet-server/mining_sql"
	"xwallet-server/nft_http"
	"xwallet-server/nft_sql"
	"xwallet-server/nord_http"
	"xwallet-server/nord_sql"
	"xwallet-server/p2p_http"
	"xwallet-server/p2p_sql"
	"xwallet-server/pixel_engine"
	"xwallet-server/pixel_http"
	"xwallet-server/pixel_sql"
	"xwallet-server/poker_http"
	"xwallet-server/poker_sql"
	"xwallet-server/positions_engine"
	"xwallet-server/positions_http"
	"xwallet-server/positions_sql"
	"xwallet-server/priceoracle"
	"xwallet-server/prime_http"
	"xwallet-server/prime_sql"
	"xwallet-server/profile_http"
	"xwallet-server/profile_sql"
	"xwallet-server/promo_http"
	"xwallet-server/promo_sql"
	"xwallet-server/referral_http"
	"xwallet-server/referral_sql"
	"xwallet-server/rewards_http"
	"xwallet-server/rewards_sql"
	"xwallet-server/rocket_engine"
	"xwallet-server/rocket_http"
	"xwallet-server/rocket_sql"
	"xwallet-server/savings_http"
	"xwallet-server/savings_sql"
	"xwallet-server/sealed_http"
	"xwallet-server/sealed_sql"
	"xwallet-server/slots_http"
	"xwallet-server/slots_sql"
	"xwallet-server/stockoracle"
	"xwallet-server/stocks_http"
	"xwallet-server/stocks_sql"
	"xwallet-server/sync_http"
	"xwallet-server/sync_sql"
	"xwallet-server/telegram"
	"xwallet-server/ticket_http"
	"xwallet-server/ticket_sql"
	"xwallet-server/transfer_http"
	"xwallet-server/transfer_sql"
	"xwallet-server/user_vouchers_http"
	"xwallet-server/user_vouchers_sql"
	"xwallet-server/users_sql"
	"xwallet-server/voucher_sql"
	"xwallet-server/wallet_http"
	"xwallet-server/wallet_sql"
)

func main() {
	if os.Getenv("JWT_SECRET") == "" {
		log.Fatal("JWT_SECRET is not set")
	}
	if os.Getenv("ALLOWED_ORIGIN") == "" {
		log.Println("WARNING: ALLOWED_ORIGIN is not set — CORS will block your frontend")
	}

	ctx := context.Background()

	pool, err := db_connection.CreateConnection(ctx)
	if err != nil {
		log.Fatal("could not connect to database: ", err)
	}
	defer pool.Close()

	if err := promo_sql.EmergencyDedupeAndFix(ctx, pool); err != nil {
		log.Println("WARNING: emergency dedupe failed (non-fatal, continuing): ", err)
	}
	if err := users_sql.CreateUsersTable(ctx, pool); err != nil {
		log.Fatal("users table: ", err)
	}
	if err := users_sql.MigratePlayerIDToVarchar(ctx, pool); err != nil {
		log.Fatal("player_id migration: ", err)
	}
	if err := wallet_sql.CreateWalletsTable(ctx, pool); err != nil {
		log.Fatal("wallets table: ", err)
	}
	if err := prime_sql.CreatePrimeSubscriptionsTable(ctx, pool); err != nil {
		log.Fatal("prime_subscriptions table: ", err)
	}
	if err := referral_sql.CreateReferralsTable(ctx, pool); err != nil {
		log.Fatal("referrals table: ", err)
	}
	if err := referral_sql.CreateReferralLinksTable(ctx, pool); err != nil {
		log.Fatal("referral_links table: ", err)
	}
	if err := referral_sql.MigrateReferralsSchema(ctx, pool); err != nil {
		log.Fatal("referrals migration: ", err)
	}
	if err := contacts_sql.EnableTrgmExtension(ctx, pool); err != nil {
		log.Fatal("pg_trgm extension: ", err)
	}
	if err := contacts_sql.AddSearchIndexes(ctx, pool); err != nil {
		log.Fatal("search indexes: ", err)
	}
	if err := referral_sql.CreateCommissionRatesTable(ctx, pool); err != nil {
		log.Fatal("referral_commission_rates table: ", err)
	}
	if err := referral_sql.SeedCommissionRates(ctx, pool); err != nil {
		log.Fatal("seeding commission rates: ", err)
	}
	if err := voucher_sql.CreateVouchersTable(ctx, pool); err != nil {
		log.Fatal("vouchers table: ", err)
	}
	if err := card_history_sql.CreateCardHistoryTable(ctx, pool); err != nil {
		log.Fatal("card_history table: ", err)
	}
	if err := card_sql.CreateCryptoCardsTable(ctx, pool); err != nil {
		log.Fatal("crypto_cards table: ", err)
	}
	if err := positions_sql.CreatePositionsTable(ctx, pool); err != nil {
		log.Fatal("positions table: ", err)
	}
	if err := transfer_sql.CreateTransfersTable(ctx, pool); err != nil {
		log.Fatal("transfers table: ", err)
	}
	if err := battlepass_sql.CreateBattlepassProgressTable(ctx, pool); err != nil {
		log.Fatal("battlepass_progress table: ", err)
	}
	if err := users_sql.MigrateXIdColumn(ctx, pool); err != nil {
		log.Fatal("users xid_verified migration: ", err)
	}
	if err := users_sql.MigrateSessionsAndPIN(ctx, pool); err != nil {
		log.Fatal("users sessions/pin migration: ", err)
	}
	if err := telegram.Migrate(ctx, pool); err != nil {
		log.Fatal("telegram_links table: ", err)
	}
	if err := promo_sql.CreatePromoCodesTable(ctx, pool); err != nil {
		log.Fatal("promo_codes table: ", err)
	}
	if err := promo_sql.MigratePromoV2(ctx, pool); err != nil {
		log.Fatal("promo_codes v2 migration: ", err)
	}
	if err := checks_sql.Migrate(ctx, pool); err != nil {
		log.Fatal("drop_checks migration: ", err)
	}
	if err := chat_sql.Migrate(ctx, pool); err != nil {
		log.Fatal("chat migration: ", err)
	}
	if err := sealed_sql.Migrate(ctx, pool); err != nil {
		log.Fatal("sealed_envelopes migration: ", err)
	}
	chatHub := chat_http.NewHub()
	if err := user_vouchers_sql.CreateUserVouchersTable(ctx, pool); err != nil {
		log.Fatal("user_vouchers table: ", err)
	}
	if err := wallet_sql.AddLavxBalanceColumn(ctx, pool); err != nil {
		log.Fatal("lavx_balance migration: ", err)
	}
	if err := contacts_sql.CreateContactsTable(ctx, pool); err != nil {
		log.Fatal("contacts table: ", err)
	}
	if err := promo_sql.CreateRedemptionsTable(ctx, pool); err != nil {
		log.Fatal("promo_code_redemptions table: ", err)
	}
	if err := battlepass_sql.MigrateBattlepassSchema(ctx, pool); err != nil {
		log.Fatal("battlepass schema migration: ", err)
	}
	if err := battlepass_sql.MigrateXpAwardedColumns(ctx, pool); err != nil {
		log.Fatal("xp_awarded columns migration: ", err)
	}
	if err := battlepass_sql.BPMigrateV2(ctx, pool); err != nil {
		log.Fatal("battlepass v2 schema migration: ", err)
	}
	if _, err := battlepass_sql.BPEnsureSeason(ctx, pool); err != nil {
		log.Fatal("battlepass season: ", err)
	}
	if err := battlepass_sql.BPRetranslateQuestTitles(ctx, pool); err != nil {
		log.Fatal("battlepass quest titles: ", err)
	}
	if err := user_vouchers_sql.MigrateTimedVoucherTypes(ctx, pool); err != nil {
		log.Fatal("timed voucher types migration: ", err)
	}
	if err := user_vouchers_sql.MigrateVouchersV2(ctx, pool); err != nil {
		log.Fatal("vouchers v2 migration: ", err)
	}
	if err := stocks_sql.MigrateStocksSchema(ctx, pool); err != nil {
		log.Fatal("stocks schema migration: ", err)
	}
	if err := bankcards_sql.MigrateBankCardsSchema(ctx, pool); err != nil {
		log.Fatal("bank cards migration: ", err)
	}
	if err := savings_sql.CreateSavingsTables(ctx, pool); err != nil {
		log.Fatal("savings tables: ", err)
	}
	if err := rocket_sql.MigrateRocketSchema(ctx, pool); err != nil {
		log.Fatal("rocket schema migration: ", err)
	}
	if err := user_vouchers_sql.MigrateClaimsLogWidth(ctx, pool); err != nil {
		log.Fatal("voucher claims log width migration: ", err)
	}
	if err := transfer_sql.AddReferenceCodeColumn(ctx, pool); err != nil {
		log.Fatal("transfers reference_code migration: ", err)
	}
	if err := transfer_sql.AddNoteColumn(ctx, pool); err != nil {
		log.Fatal("transfers note migration: ", err)
	}
	if err := positions_sql.MigrateTimeTradeSchema(ctx, pool); err != nil {
		log.Fatal("time trade schema migration: ", err)
	}
	if err := positions_sql.MigrateIdempotencyKey(ctx, pool); err != nil {
		log.Fatal("idempotency key migration: ", err)
	}
	if err := wallet_sql.FixDefaultBalance(ctx, pool); err != nil {
		log.Fatal("wallet default balance migration: ", err)
	}
	if err := p2p_sql.MigrateP2PSchema(ctx, pool); err != nil {
		log.Fatal("p2p schema migration: ", err)
	}
	if err := commodities_sql.MigrateCommoditiesSchema(ctx, pool); err != nil {
		log.Fatal("commodities schema migration: ", err)
	}
	if err := pixel_sql.MigratePixelSchema(ctx, pool); err != nil {
		log.Fatal("pixel schema migration: ", err)
	}
	if err := flip_sql.MigrateFlipSchema(ctx, pool); err != nil {
		log.Fatal("flip schema migration: ", err)
	}
	if err := ticket_sql.MigrateTicketSchema(ctx, pool); err != nil {
		log.Fatal("ticket schema migration: ", err)
	}
	if err := users_sql.MigrateBanSchema(ctx, pool); err != nil {
		log.Fatalf("migrate ban schema: %v", err)
	}
	if err := mining_sql.MigrateMiningSchema(ctx, pool); err != nil {
		log.Fatal("mining schema migration: ", err)
	}
	if err := rewards_sql.MigrateRewardsSchema(ctx, pool); err != nil {
		log.Fatal("rewards schema migration: ", err)
	}
	if err := nft_sql.MigrateSchema(ctx, pool); err != nil {
		log.Fatal("nft schema migration: ", err)
	}
	if err := empire_sql.CreateEmpireTables(ctx, pool); err != nil {
		log.Fatal("empire tables: ", err)
	}
	if err := empire_sql.SeedEmpireAssets(ctx, pool); err != nil {
		log.Fatal("empire seed: ", err)
	}
	if err := slots_sql.MigrateSlotsSchema(ctx, pool); err != nil {
		log.Fatal("slots migrate: ", err)
	}
	if err := poker_sql.MigratePokerSchema(ctx, pool); err != nil {
		log.Fatal("poker migrate: ", err)
	}
	if err := blackjack_sql.MigrateBlackjackSchema(ctx, pool); err != nil {
		log.Fatal("blackjack migrate: ", err)
	}

	if err := profile_sql.MigrateSchema(ctx, pool); err != nil {
		log.Fatal("profile/community schema migration: ", err)
	}

	if err := nord_sql.MigrateNordSchema(ctx, pool); err != nil {
		log.Fatal("nord schema migration: ", err)
	}
	if err := announcements_sql.MigrateSchema(ctx, pool); err != nil {
		log.Fatal("announcements schema migration: ", err)
	}
	if err := sync_sql.MigrateSyncSchema(ctx, pool); err != nil {
		log.Fatal("sync schema migration: ", err)
	}

	log.Println("all tables ready")

	adminExists, err := users_sql.PlayerIDExists(ctx, pool, "000001")
	if err != nil {
		log.Fatal(err)
	}
	if !adminExists {
		err := users_sql.InsertUser(ctx, pool, "000001", "xlavelia",
			"$2b$10$XGfUWvKFBaSEYmn/4ZcTW.GJVLegoAZmBV3FaBL92cDz7vAvjFQA.", true)
		if err != nil {
			log.Fatal(err)
		}
		log.Println("admin account seeded")
	}

	http.HandleFunc("/auth/register", auth_http.WithCORS(auth_http.RegisterHandler(pool)))
	http.HandleFunc("/auth/login", auth_http.WithCORS(auth_http.LoginHandler(pool)))
	http.HandleFunc("/auth/generate-id", auth_http.WithCORS(auth_http.GenerateIDHandler(pool)))
	http.HandleFunc("/auth/me", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.MeHandler(pool))))
	http.HandleFunc("/auth/sessions", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.ListSessionsHandler(pool))))
	http.HandleFunc("/auth/sessions/revoke-others", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RevokeOtherSessionsHandler(pool))))
	http.HandleFunc("/auth/sessions/revoke", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RevokeSessionHandler(pool))))
	http.HandleFunc("/auth/pin/status", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.PinStatusHandler(pool))))
	http.HandleFunc("/auth/pin/set", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.SetPinHandler(pool))))
	http.HandleFunc("/auth/pin/verify", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.VerifyPinHandler(pool))))
	http.HandleFunc("/auth/pin/disable", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.DisablePinHandler(pool))))
	http.HandleFunc("/xid/status", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.XIdStatusHandler(pool))))
	http.HandleFunc("/telegram/webapp/verify", auth_http.WithCORS(auth_http.RequireAuth(pool, telegram.WebAppVerifyHandler(pool))))
	http.HandleFunc("/telegram/oidc/config", auth_http.WithCORS(telegram.OIDCConfigHandler()))
	http.HandleFunc("/telegram/oidc/start", auth_http.WithCORS(auth_http.RequireAuth(pool, telegram.OIDCStartHandler(pool))))
	http.HandleFunc("/telegram/oidc/callback", auth_http.WithCORS(auth_http.RequireAuth(pool, telegram.OIDCCallbackHandler(pool))))
	http.HandleFunc("/auth/delete-account", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.DeleteAccountHandler(pool))))
	profile_http.RegisterRoutes(http.DefaultServeMux, pool)
	http.HandleFunc("/wallet", auth_http.WithCORS(auth_http.RequireAuth(pool, wallet_http.GetWalletHandler(pool))))
	http.HandleFunc("/positions/open", auth_http.WithCORS(auth_http.RequireAuth(pool, positions_http.OpenPositionHandler(pool))))
	http.HandleFunc("/positions/close", auth_http.WithCORS(auth_http.RequireAuth(pool, positions_http.ClosePositionHandler(pool))))
	http.HandleFunc("/positions/open-list", auth_http.WithCORS(auth_http.RequireAuth(pool, positions_http.ListOpenPositionsHandler(pool))))
	http.HandleFunc("/positions/closed-list", auth_http.WithCORS(auth_http.RequireAuth(pool, positions_http.ListClosedPositionsHandler(pool))))
	http.HandleFunc("/transfers/list", auth_http.WithCORS(auth_http.RequireAuth(pool, transfer_http.ListTransfersHandler(pool))))
	http.HandleFunc("/users/search", auth_http.WithCORS(auth_http.RequireAuth(pool, contacts_http.SearchUsersHandler(pool))))
	http.HandleFunc("/bankcards/search", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.SearchHandler(pool))))
	http.HandleFunc("/contacts/add", auth_http.WithCORS(auth_http.RequireAuth(pool, contacts_http.AddContactHandler(pool))))
	http.HandleFunc("/contacts/list", auth_http.WithCORS(auth_http.RequireAuth(pool, contacts_http.ListContactsHandler(pool))))
	http.HandleFunc("/transfers/send", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, transfer_http.SendTransferHandler(pool))))))
	http.HandleFunc("/transfers/detail", auth_http.WithCORS(auth_http.RequireAuth(pool, transfer_http.GetTransferDetailHandler(pool))))
	http.HandleFunc("/checks/create", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, checks_http.CreateHandler(pool))))))
	http.HandleFunc("/checks/my", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, checks_http.MyHandler(pool)))))
	http.HandleFunc("/checks/detail", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, checks_http.DetailHandler(pool)))))
	http.HandleFunc("/checks/claim", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, checks_http.ClaimHandler(pool)))))
	http.HandleFunc("/checks/cancel", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, checks_http.CancelHandler(pool)))))
	http.HandleFunc("/chat/list", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.ListHandler(pool, chatHub)))))
	http.HandleFunc("/chat/messages", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.MessagesHandler(pool, chatHub)))))
	http.HandleFunc("/chat/send", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.SendHandler(pool, chatHub)))))
	http.HandleFunc("/chat/transfer", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, chat_http.TransferHandler(pool, chatHub))))))
	http.HandleFunc("/chat/request", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.RequestHandler(pool, chatHub)))))
	http.HandleFunc("/chat/request/pay", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, chat_http.PayRequestHandler(pool, chatHub))))))
	http.HandleFunc("/chat/check", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, chat_http.SendCheckHandler(pool, chatHub))))))
	http.HandleFunc("/chat/typing", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.TypingHandler(pool, chatHub)))))
	http.HandleFunc("/chat/react", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.ReactHandler(pool, chatHub)))))
	http.HandleFunc("/chat/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.DeleteHandler(pool, chatHub)))))
	http.HandleFunc("/chat/peer-settings", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.PeerSettingsHandler(pool)))))
	http.HandleFunc("/chat/prefs", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.PrefsHandler(pool)))))
	http.HandleFunc("/chat/stream", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, chat_http.StreamHandler(pool, chatHub)))))
	http.HandleFunc("/sealed/inventory", auth_http.WithCORS(auth_http.RequireAuth(pool, sealed_http.InventoryHandler(pool))))
	http.HandleFunc("/sealed/send", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, sealed_http.SendHandler(pool))))))
	http.HandleFunc("/sealed/pending", auth_http.WithCORS(auth_http.RequireAuth(pool, sealed_http.PendingHandler(pool))))
	http.HandleFunc("/sealed/open", auth_http.WithCORS(auth_http.RequireAuth(pool, sealed_http.OpenHandler(pool))))
	http.HandleFunc("/sealed/history", auth_http.WithCORS(auth_http.RequireAuth(pool, sealed_http.HistoryHandler(pool))))
	http.HandleFunc("/admin/sealed/create", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(sealed_http.AdminCreateHandler(pool)))))
	http.HandleFunc("/admin/sealed/list", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(sealed_http.AdminListHandler(pool)))))
	http.HandleFunc("/admin/sealed/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(sealed_http.AdminDeleteHandler(pool)))))
	http.HandleFunc("/contacts/remove", auth_http.WithCORS(auth_http.RequireAuth(pool, contacts_http.RemoveContactHandler(pool))))
	http.HandleFunc("/card", auth_http.WithCORS(auth_http.RequireAuth(pool, card_http.GetCardHandler(pool))))
	http.HandleFunc("/tradecoin", auth_http.WithCORS(auth_http.RequireAuth(pool, card_http.TradeHandler(pool))))
	http.HandleFunc("/swap", auth_http.WithCORS(auth_http.RequireAuth(pool, card_http.SwapHandler(pool))))
	http.HandleFunc("/card/history", auth_http.WithCORS(auth_http.RequireAuth(pool, card_http.ListCardHistoryHandler(pool))))
	http.HandleFunc("/vouchers/state", auth_http.WithCORS(auth_http.RequireAuth(pool, user_vouchers_http.StateHandler(pool))))
	http.HandleFunc("/vouchers/gifts/claim-free", auth_http.WithCORS(auth_http.RequireAuth(pool, user_vouchers_http.ClaimFreeGiftHandler(pool))))
	http.HandleFunc("/vouchers/gifts/open", auth_http.WithCORS(auth_http.RequireAuth(pool, user_vouchers_http.OpenGiftHandler(pool))))
	http.HandleFunc("/vouchers/list", auth_http.WithCORS(auth_http.RequireAuth(pool, user_vouchers_http.ListVouchersHandler(pool))))
	http.HandleFunc("/vouchers/activate", auth_http.WithCORS(auth_http.RequireAuth(pool, user_vouchers_http.ActivateVoucherHandler(pool))))
	http.HandleFunc("/vouchers/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, user_vouchers_http.DeleteVoucherHandler(pool))))
	http.HandleFunc("/vouchers/dev-grant", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(user_vouchers_http.DevGrantHandler(pool)))))
	http.HandleFunc("/vouchers/dev-reset", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(user_vouchers_http.DevResetHandler(pool)))))
	http.HandleFunc("/referral", auth_http.WithCORS(auth_http.RequireAuth(pool, referral_http.GetReferralHandler(pool))))
	http.HandleFunc("/referral/dev-add-xp", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(referral_http.DevAddXPHandler(pool)))))
	http.HandleFunc("/promo/redeem", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, promo_http.RedeemHandler(pool)))))
	http.HandleFunc("/prime", auth_http.WithCORS(auth_http.RequireAuth(pool, prime_http.GetPrimeStatusHandler(pool))))
	http.HandleFunc("/prime/purchase", auth_http.WithCORS(auth_http.RequireAuth(pool, prime_http.PurchaseHandler(pool))))
	http.HandleFunc("/battlepass", auth_http.WithCORS(auth_http.RequireAuth(pool, battlepass_http.BPStateHandler(pool))))
	http.HandleFunc("/battlepass/pass", auth_http.WithCORS(auth_http.RequireAuth(pool, battlepass_http.BPPurchaseHandler(pool))))
	http.HandleFunc("/battlepass/claim", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, battlepass_http.BPClaimHandler(pool)))))
	http.HandleFunc("/battlepass/quests", auth_http.WithCORS(auth_http.RequireAuth(pool, battlepass_http.BPQuestsHandler(pool))))
	http.HandleFunc("/battlepass/quests/claim", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, battlepass_http.BPQuestClaimHandler(pool)))))
	http.HandleFunc("/battlepass/case/open", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, battlepass_http.BPCaseOpenHandler(pool)))))
	http.HandleFunc("/auth/change-password", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.ChangePasswordHandler(pool))))
	http.HandleFunc("/auth/update-username", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.UpdateUsernameHandler(pool))))
	http.HandleFunc("/admin/stats", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.GetStatsHandler(pool)))))
	http.HandleFunc("/admin/users", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.ListUsersHandler(pool)))))
	http.HandleFunc("/admin/users/detail", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.GetUserDetailHandler(pool)))))
	http.HandleFunc("/admin/users/set-balance", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.SetBalanceHandler(pool)))))
	http.HandleFunc("/admin/users/set-lavx", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.SetLavxHandler(pool)))))
	http.HandleFunc("/admin/users/grant-status", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.GrantStatusHandler(pool)))))
	http.HandleFunc("/admin/users/grant-voucher", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.GrantVoucherGiftHandler(pool)))))
	http.HandleFunc("/admin/users/revoke-status", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.RevokeStatusHandler(pool)))))
	http.HandleFunc("/admin/users/set-admin", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.SetAdminHandler(pool)))))
	http.HandleFunc("/admin/users/set-verified", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.SetVerifiedHandler(pool)))))
	http.HandleFunc("/admin/economy", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.GetEconomyHandler(pool)))))
	http.HandleFunc("/admin/users/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.DeleteUserHandler(pool)))))
	http.HandleFunc("/admin/promos", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.ListPromosHandler(pool)))))
	http.HandleFunc("/admin/promos/create", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.CreatePromoHandler(pool)))))
	http.HandleFunc("/admin/promos/toggle", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.TogglePromoHandler(pool)))))
	http.HandleFunc("/admin/promos/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.DeletePromoHandler(pool)))))
	http.HandleFunc("/savings", auth_http.WithCORS(auth_http.RequireAuth(pool, savings_http.GetSavingsHandler(pool))))
	http.HandleFunc("/savings/deposit", auth_http.WithCORS(auth_http.RequireAuth(pool, savings_http.DepositHandler(pool))))
	http.HandleFunc("/savings/withdraw", auth_http.WithCORS(auth_http.RequireAuth(pool, savings_http.WithdrawHandler(pool))))
	http.HandleFunc("/bankcards", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.ListHandler(pool))))
	http.HandleFunc("/bankcards/open", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.OpenHandler(pool))))
	http.HandleFunc("/bankcards/topup", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.TopUpHandler(pool))))
	http.HandleFunc("/bankcards/design", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.DesignHandler(pool))))
	http.HandleFunc("/bankcards/custom/charge", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.CustomChargeHandler(pool))))
	http.HandleFunc("/bankcards/select-active", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.SelectActiveHandler(pool))))
	http.HandleFunc("/bankcards/close", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.CloseHandler(pool))))
	http.HandleFunc("/bankcards/resolve", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.ResolveHandler(pool))))
	http.HandleFunc("/home/summary", auth_http.WithCORS(auth_http.RequireAuth(pool, home_http.GetSummaryHandler(pool))))
	http.HandleFunc("/history/activity", auth_http.WithCORS(auth_http.RequireAuth(pool, home_http.GetActivityHandler(pool))))
	http.HandleFunc("/stocks/catalog", auth_http.WithCORS(auth_http.RequireAuth(pool, stocks_http.CatalogHandler(pool))))
	http.HandleFunc("/stocks/chart", auth_http.WithCORS(auth_http.RequireAuth(pool, stocks_http.ChartHandler(pool))))
	http.HandleFunc("/stocks/portfolio", auth_http.WithCORS(auth_http.RequireAuth(pool, stocks_http.PortfolioHandler(pool))))
	http.HandleFunc("/stocks/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, stocks_http.BuyHandler(pool))))
	http.HandleFunc("/stocks/sell", auth_http.WithCORS(auth_http.RequireAuth(pool, stocks_http.SellHandler(pool))))
	http.HandleFunc("/rocket/state", auth_http.WithCORS(auth_http.RequireAuth(pool, rocket_http.StateHandler(pool))))
	http.HandleFunc("/rocket/bet", auth_http.WithCORS(auth_http.RequireAuth(pool, rocket_http.BetHandler(pool))))
	http.HandleFunc("/rocket/cashout", auth_http.WithCORS(auth_http.RequireAuth(pool, rocket_http.CashoutHandler(pool))))
	http.HandleFunc("/p2p/listings", auth_http.WithCORS(auth_http.RequireAuth(pool, p2p_http.ListListingsHandler(pool))))
	http.HandleFunc("/p2p/listings/detail", auth_http.WithCORS(auth_http.RequireAuth(pool, p2p_http.ListingDetailHandler(pool))))
	http.HandleFunc("/p2p/my-listings", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.MyListingsHandler(pool)))))
	http.HandleFunc("/p2p/listings/create", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.CreateListingHandler(pool)))))
	http.HandleFunc("/p2p/listings/close", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.CloseListingHandler(pool)))))
	http.HandleFunc("/p2p/market-price", auth_http.WithCORS(auth_http.RequireAuth(pool, p2p_http.MarketPriceHandler(pool))))
	http.HandleFunc("/p2p/merchant/status", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.MerchantStatusHandler(pool)))))
	http.HandleFunc("/p2p/merchant/apply", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.BecomeMerchantHandler(pool)))))
	http.HandleFunc("/p2p/merchant/withdraw", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.WithdrawDepositHandler(pool)))))
	http.HandleFunc("/p2p/deals/create", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, auth_http.RequirePIN(pool, p2p_http.CreateDealHandler(pool))))))
	http.HandleFunc("/p2p/deals/confirm", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.ConfirmDealHandler(pool)))))
	http.HandleFunc("/p2p/deals/cancel", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.CancelDealHandler(pool)))))
	http.HandleFunc("/p2p/deals/my", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.MyDealsHandler(pool)))))
	http.HandleFunc("/p2p/deals/detail", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, p2p_http.DealDetailHandler(pool)))))
	http.HandleFunc("/bankcards/withdraw", auth_http.WithCORS(auth_http.RequireAuth(pool, bankcards_http.WithdrawHandler(pool))))
	http.HandleFunc("/positions/open-time", auth_http.WithCORS(auth_http.RequireAuth(pool, positions_http.OpenTimeTradeHandler(pool))))
	http.HandleFunc("/commodities/catalog", auth_http.WithCORS(auth_http.RequireAuth(pool, commodities_http.CatalogHandler(pool))))
	http.HandleFunc("/commodities/chart", auth_http.WithCORS(auth_http.RequireAuth(pool, commodities_http.ChartHandler(pool))))
	http.HandleFunc("/commodities/portfolio", auth_http.WithCORS(auth_http.RequireAuth(pool, commodities_http.PortfolioHandler(pool))))
	http.HandleFunc("/commodities/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, commodities_http.BuyHandler(pool))))
	http.HandleFunc("/commodities/sell", auth_http.WithCORS(auth_http.RequireAuth(pool, commodities_http.SellHandler(pool))))
	http.HandleFunc("/pixel/state", auth_http.WithCORS(auth_http.RequireAuth(pool, pixel_http.StateHandler(pool))))
	http.HandleFunc("/pixel/bet", auth_http.WithCORS(auth_http.RequireAuth(pool, pixel_http.BetHandler(pool))))
	http.HandleFunc("/pixel/reveal", auth_http.WithCORS(auth_http.RequireAuth(pool, pixel_http.RevealHandler(pool))))
	http.HandleFunc("/pixel/cashout", auth_http.WithCORS(auth_http.RequireAuth(pool, pixel_http.CashoutHandler(pool))))
	http.HandleFunc("/rewards/state", auth_http.WithCORS(auth_http.RequireAuth(pool, rewards_http.StateHandler(pool))))
	http.HandleFunc("/rewards/claim", auth_http.WithCORS(auth_http.RequireAuth(pool, rewards_http.ClaimHandler(pool))))
	http.HandleFunc("/nft/state", auth_http.WithCORS(auth_http.RequireAuth(pool, nft_http.StateHandler(pool))))
	http.HandleFunc("/nft/market", auth_http.WithCORS(auth_http.RequireAuth(pool, nft_http.MarketHandler(pool))))
	http.HandleFunc("/nft/collect", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.CollectHandler(pool)))))
	http.HandleFunc("/nft/sell", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.SellHandler(pool)))))
	http.HandleFunc("/nft/list", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.ListHandler(pool)))))
	http.HandleFunc("/nft/unlist", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.UnlistHandler(pool)))))
	http.HandleFunc("/nft/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.BuyHandler(pool)))))
	http.HandleFunc("/nft/game/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.GameBuyHandler(pool)))))
	http.HandleFunc("/nft/packs/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.PackBuyHandler(pool)))))
	http.HandleFunc("/nft/upgrade", auth_http.WithCORS(auth_http.RequireAuth(pool, nft_http.UpgradeOptionsHandler(pool))))
	http.HandleFunc("/nft/upgrade/run", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.UpgradeHandler(pool)))))
	http.HandleFunc("/nft/merge/run", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireXId(pool, nft_http.MergeHandler(pool)))))
	http.HandleFunc("/flip/state", auth_http.WithCORS(auth_http.RequireAuth(pool, flip_http.StateHandler(pool))))
	http.HandleFunc("/flip/bet", auth_http.WithCORS(auth_http.RequireAuth(pool, flip_http.BetHandler(pool))))
	http.HandleFunc("/ticket/state", auth_http.WithCORS(auth_http.RequireAuth(pool, ticket_http.StateHandler(pool))))
	http.HandleFunc("/ticket/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, ticket_http.BuyHandler(pool))))
	http.HandleFunc("/ticket/open", auth_http.WithCORS(auth_http.RequireAuth(pool, ticket_http.OpenHandler(pool))))
	http.HandleFunc("/auth/status", auth_http.WithCORS(auth_http.RequireAuthAllowingBanned(pool, auth_http.AuthStatusHandler(pool))))
	http.HandleFunc("/app/status", auth_http.WithCORS(auth_http.AppStatusHandler(pool)))
	http.HandleFunc("/admin/users/ban", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.BanUserHandler(pool)))))
	http.HandleFunc("/admin/users/unban", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.UnbanUserHandler(pool)))))
	http.HandleFunc("/admin/maintenance", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.GetMaintenanceHandler(pool)))))
	http.HandleFunc("/admin/maintenance/set", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.SetMaintenanceHandler(pool)))))
	http.HandleFunc("/admin/maintenance/clear", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.ClearMaintenanceHandler(pool)))))
	http.HandleFunc("/admin/nft/overview", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.NftOverviewHandler(pool)))))
	http.HandleFunc("/admin/nft/player", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.NftPlayerHandler(pool)))))
	http.HandleFunc("/admin/nft/action", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.NftActionHandler(pool)))))
	http.HandleFunc("/admin/progress", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.ProgressHandler(pool)))))
	http.HandleFunc("/admin/progress/action", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(admin_http.ProgressActionHandler(pool)))))
	http.HandleFunc("/announcements/active", auth_http.WithCORS(auth_http.RequireAuth(pool, announcements_http.ActiveHandler(pool))))
	http.HandleFunc("/announcements/all", auth_http.WithCORS(auth_http.RequireAuth(pool, announcements_http.AllHandler(pool))))
	http.HandleFunc("/announcements/dismiss", auth_http.WithCORS(auth_http.RequireAuth(pool, announcements_http.DismissHandler(pool))))
	http.HandleFunc("/admin/announcements", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(announcements_http.AdminListHandler(pool)))))
	http.HandleFunc("/admin/announcements/create", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(announcements_http.AdminCreateHandler(pool)))))
	http.HandleFunc("/admin/announcements/reset", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(announcements_http.AdminResetHandler(pool)))))
	http.HandleFunc("/admin/announcements/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, auth_http.RequireAdmin(announcements_http.AdminDeleteHandler(pool)))))
	http.HandleFunc("/mining/state", auth_http.WithCORS(auth_http.RequireAuth(pool, mining_http.StateHandler(pool))))
	http.HandleFunc("/mining/servers/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, mining_http.BuyServerHandler(pool))))
	http.HandleFunc("/mining/servers/wake", auth_http.WithCORS(auth_http.RequireAuth(pool, mining_http.WakeServerHandler(pool))))
	http.HandleFunc("/mining/servers/delete", auth_http.WithCORS(auth_http.RequireAuth(pool, mining_http.DeleteServerHandler(pool))))
	http.HandleFunc("/mining/servers/upgrade", auth_http.WithCORS(auth_http.RequireAuth(pool, mining_http.UpgradeServerHandler(pool))))
	http.HandleFunc("/mining/items/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, mining_http.BuyItemHandler(pool))))
	http.HandleFunc("/empire/state", auth_http.WithCORS(auth_http.RequireAuth(pool, empire_http.StateHandler(pool))))
	http.HandleFunc("/empire/action", auth_http.WithCORS(auth_http.RequireAuth(pool, empire_http.ActionHandler(pool))))
	http.HandleFunc("/slots/state", auth_http.WithCORS(auth_http.RequireAuth(pool, slots_http.StateHandler(pool))))
	http.HandleFunc("/slots/action", auth_http.WithCORS(auth_http.RequireAuth(pool, slots_http.ActionHandler(pool))))
	http.HandleFunc("/blackjack/state", auth_http.WithCORS(auth_http.RequireAuth(pool, blackjack_http.StateHandler(pool))))
	http.HandleFunc("/blackjack/deal", auth_http.WithCORS(auth_http.RequireAuth(pool, blackjack_http.DealHandler(pool))))
	http.HandleFunc("/blackjack/action", auth_http.WithCORS(auth_http.RequireAuth(pool, blackjack_http.ActionHandler(pool))))
	http.HandleFunc("/poker/create", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.CreateHandler(pool))))
	http.HandleFunc("/poker/state", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.StateHandler(pool))))
	http.HandleFunc("/poker/action", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.ActionHandler(pool))))
	http.HandleFunc("/poker/join", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.JoinHandler(pool))))
	http.HandleFunc("/poker/rooms", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.PublicRoomsHandler(pool))))
	http.HandleFunc("/poker/next", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.NextHandHandler(pool))))
	http.HandleFunc("/poker/leave", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.LeaveHandler(pool))))
	http.HandleFunc("/poker/step", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.StepHandler(pool))))
	http.HandleFunc("/poker/undo", auth_http.WithCORS(auth_http.RequireAuth(pool, poker_http.UndoHandler(pool))))
	http.HandleFunc("/nord/state", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.StateHandler(pool))))
	http.HandleFunc("/nord/shop/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.BuyHandler(pool))))
	http.HandleFunc("/nord/shop/sell", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.SellHandler(pool))))
	http.HandleFunc("/nord/build/install", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.InstallHandler(pool))))
	http.HandleFunc("/nord/build/remove", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.RemoveHandler(pool))))
	http.HandleFunc("/nord/wire/connect", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.ConnectHandler(pool))))
	http.HandleFunc("/nord/wire/disconnect", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.DisconnectHandler(pool))))
	http.HandleFunc("/nord/exchange", auth_http.WithCORS(auth_http.RequireAuth(pool, nord_http.ExchangeHandler(pool))))
	http.HandleFunc("/sync/state", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.StateHandler(pool))))
	http.HandleFunc("/sync/keys/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.BuyKeyHandler(pool))))
	http.HandleFunc("/sync/keys/redeem", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.RedeemKeyHandler(pool))))
	http.HandleFunc("/sync/nodes/mount", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.MountNodeHandler(pool))))
	http.HandleFunc("/sync/nodes/unmount", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.UnmountNodeHandler(pool))))
	http.HandleFunc("/sync/nodes/sell", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.SellNodeHandler(pool))))
	http.HandleFunc("/sync/plugins/buy", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.BuyPluginHandler(pool))))
	http.HandleFunc("/sync/plugins/attach", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.AttachPluginHandler(pool))))
	http.HandleFunc("/sync/plugins/detach", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.DetachPluginHandler(pool))))
	http.HandleFunc("/sync/claim", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.ClaimHandler(pool))))
	http.HandleFunc("/sync/slots/unlock", auth_http.WithCORS(auth_http.RequireAuth(pool, sync_http.UnlockSlotHandler(pool))))

	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	flip_engine.Start(pool)
	pixel_engine.Start(pool)
	commodityoracle.Start()
	positions_engine.StartTimeTradeSettler(pool)
	p2p_sql.StartExpiryWorker(pool)
	rocket_engine.Start(pool)

	stockoracle.Start()
	priceoracle.Start()

	positions_http.StartLiquidationWorker(pool)
	savings_sql.StartInterestWorker(pool)
	p2p_sql.SeedOfficialListings(ctx, pool)

	log.Println("Auth server running on :" + port)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           gzipMiddleware(http.DefaultServeMux),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	wroteHeader bool
	skipGzip    bool
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if status == http.StatusNoContent || status == http.StatusNotModified || g.Header().Get("Content-Encoding") != "" {
		g.skipGzip = true
		g.ResponseWriter.WriteHeader(status)
		return
	}
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.skipGzip {
		return g.ResponseWriter.Write(b)
	}
	return g.gw.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	if !g.skipGzip {
		_ = g.gw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions || r.Header.Get("Upgrade") != "" || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		gw := gzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(w)
		grw := &gzipResponseWriter{ResponseWriter: w, gw: gw}
		defer func() {
			if !grw.skipGzip && grw.wroteHeader {
				_ = gw.Close()
			}
			gw.Reset(io.Discard)
			gzipWriterPool.Put(gw)
		}()
		next.ServeHTTP(grw, r)
	})
}
