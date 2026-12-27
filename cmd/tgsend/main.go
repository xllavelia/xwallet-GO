// Command tgsend sends a Telegram message from the Xavero bot to users who
// started the bot / opened its Mini App.
//
// Recipients can be passed explicitly (-to, -ids-file) or pulled from the
// telegram_links table (-all, filled automatically when a logged-in user opens
// the Mini App).
//
// Usage:
//
//	go run ./cmd/tgsend -all -text "Xavero update is live"
//	go run ./cmd/tgsend -to 123456789,987654321 -text "Hello" -button-text "Open app" -button-url https://xwallet-v.vercel.app/
//	go run ./cmd/tgsend -ids-file ids.txt -file message.html -parse HTML -dry-run
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"xwallet-server/db_connection"
	"xwallet-server/telegram"
)

func main() {
	var (
		text        = flag.String("text", "", "message text (plain text unless -parse is set)")
		file        = flag.String("file", "", "path to a UTF-8 file with the message text (used when -text is empty)")
		parse       = flag.String("parse", "", "parse mode: HTML or MarkdownV2 (empty = plain text)")
		to          = flag.String("to", "", "comma-separated Telegram chat IDs (user IDs)")
		idsFile     = flag.String("ids-file", "", "path to a file with Telegram chat IDs, one per line")
		all         = flag.Bool("all", false, "send to every linked Telegram user from the database (uses DATABASE_URL)")
		dryRun      = flag.Bool("dry-run", false, "print recipients and exit without sending")
		delay       = flag.Duration("delay", 60*time.Millisecond, "pause between messages")
		timeout     = flag.Duration("timeout", 30*time.Second, "timeout for a single sendMessage request")
		buttonText  = flag.String("button-text", "", "optional inline button text")
		buttonURL   = flag.String("button-url", "", "optional inline button URL")
		noPreview   = flag.Bool("no-preview", false, "disable link previews")
		maxAttempts = flag.Int("attempts", 3, "max attempts per recipient on rate limit")
	)
	flag.Parse()

	loadDotEnv(".env")

	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" && !*dryRun {
		fatal("TELEGRAM_BOT_TOKEN is not set (add it to the environment or to .env)")
	}

	message, err := readMessage(*text, *file)
	if err != nil {
		fatal("%v", err)
	}
	if strings.TrimSpace(message) == "" {
		fatal("message is empty: pass -text or -file")
	}

	if (*buttonText == "") != (*buttonURL == "") {
		fatal("-button-text and -button-url must be set together")
	}

	recipients, err := collectRecipients(*to, *idsFile, *all)
	if err != nil {
		fatal("%v", err)
	}
	if len(recipients) == 0 {
		fatal("no recipients: pass -to, -ids-file or -all")
	}

	if *dryRun {
		fmt.Printf("Dry run: %d recipient(s), message length %d\n", len(recipients), len([]rune(message)))
		for _, id := range recipients {
			fmt.Printf("  would send to %d\n", id)
		}
		return
	}

	client := telegram.NewClient(token)
	opts := telegram.SendOptions{
		ParseMode:             strings.TrimSpace(*parse),
		DisableWebPagePreview: *noPreview,
	}
	if *buttonText != "" {
		opts.Button = &telegram.Button{Text: *buttonText, URL: *buttonURL}
	}

	ctx := context.Background()
	var sent, blocked, failed int

	for i, id := range recipients {
		chatID := id
		delivered := false

		for attempt := 1; attempt <= *maxAttempts; attempt++ {
			reqCtx, cancel := context.WithTimeout(ctx, *timeout)
			err := client.SendMessage(reqCtx, chatID, message, opts)
			cancel()
			if err == nil {
				sent++
				delivered = true
				break
			}

			var apiErr *telegram.APIError
			if errors.As(err, &apiErr) {
				if apiErr.Blocked() {
					blocked++
					fmt.Printf("  %d: blocked the bot / chat not found (skipped)\n", chatID)
					delivered = true // counted as handled, not retried
					break
				}
				if apiErr.RetryAfter > 0 && attempt < *maxAttempts {
					wait := time.Duration(apiErr.RetryAfter+1) * time.Second
					fmt.Printf("  %d: rate limited, waiting %s\n", chatID, wait)
					time.Sleep(wait)
					continue
				}
				if apiErr.MigrateToChatID != 0 && attempt < *maxAttempts {
					chatID = apiErr.MigrateToChatID
					continue
				}
			}

			failed++
			fmt.Printf("  %d: %v\n", chatID, err)
			delivered = true
			break
		}

		if !delivered {
			failed++
			fmt.Printf("  %d: failed after %d attempts\n", chatID, *maxAttempts)
		}
		if i < len(recipients)-1 && *delay > 0 {
			time.Sleep(*delay)
		}
	}

	fmt.Printf("Done: total %d, sent %d, blocked %d, failed %d\n", len(recipients), sent, blocked, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func readMessage(textFlag, fileFlag string) (string, error) {
	if strings.TrimSpace(textFlag) != "" {
		return textFlag, nil
	}
	if strings.TrimSpace(fileFlag) != "" {
		raw, err := os.ReadFile(fileFlag)
		if err != nil {
			return "", fmt.Errorf("could not read -file: %w", err)
		}
		return strings.TrimPrefix(string(raw), "\uFEFF"), nil
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("could not read message from stdin: %w", err)
	}
	return string(raw), nil
}

func collectRecipients(to, idsFile string, all bool) ([]int64, error) {
	var ordered []int64
	seen := make(map[int64]bool)
	add := func(id int64) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		ordered = append(ordered, id)
	}

	if strings.TrimSpace(to) != "" {
		for _, part := range strings.Split(to, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid chat ID %q in -to", part)
			}
			add(id)
		}
	}

	if strings.TrimSpace(idsFile) != "" {
		f, err := os.Open(idsFile)
		if err != nil {
			return nil, fmt.Errorf("could not open -ids-file: %w", err)
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\uFEFF"))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			// Allow "123456789" or "123456789,some comment" / tab-separated exports.
			line = strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || r == '\t' || r == ' ' })[0]
			id, err := strconv.ParseInt(line, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid chat ID on line %d of %s: %q", lineNo, idsFile, line)
			}
			add(id)
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("could not read -ids-file: %w", err)
		}
	}

	if all {
		ctx := context.Background()
		pool, err := db_connection.CreateConnection(ctx)
		if err != nil {
			return nil, fmt.Errorf("could not connect to database: %w", err)
		}
		defer pool.Close()
		links, err := telegram.ListLinks(ctx, pool)
		if err != nil {
			return nil, fmt.Errorf("could not load telegram links: %w", err)
		}
		for _, l := range links {
			add(l.TelegramID)
		}
	}

	return ordered, nil
}

// loadDotEnv loads KEY=VALUE pairs from path into the process environment
// without overriding variables that are already set.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "tgsend: "+format+"\n", args...)
	os.Exit(2)
}
