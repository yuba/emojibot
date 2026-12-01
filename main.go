package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		slog.Warn("数値として読めないため既定値を使います", "key", k)
	}
	return def
}

func main() {
	base, token := os.Getenv("MISSKEY_URL"), os.Getenv("MISSKEY_TOKEN")
	if base == "" || token == "" {
		slog.Error("MISSKEY_URL と MISSKEY_TOKEN は必須です")
		os.Exit(1)
	}
	if tz := os.Getenv("TZ"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			time.Local = loc
		} else {
			slog.Warn("TZ を解釈できません", "tz", tz)
		}
	}
	dataDir := env("DATA_DIR", "/data")
	_ = os.MkdirAll(dataDir, 0o755)
	store, err := OpenStore(filepath.Join(dataDir, "emojibot.db"))
	if err != nil {
		slog.Error("DB を開けません", "err", err)
		os.Exit(1)
	}
	cfg := Config{
		BaseURL: base, Token: token,
		PollHours:      envInt("POLL_HOURS", 24),
		RenoteInterval: time.Duration(envInt("RENOTE_HOURS", 6)) * time.Hour,
		GuidanceHour:   envInt("GUIDANCE_HOUR", 21),
		MentionEvery:   time.Duration(envInt("MENTION_INTERVAL_SEC", 15)) * time.Second,
		ProposalEvery:  time.Duration(envInt("PROPOSAL_INTERVAL_SEC", 60)) * time.Second,
	}
	api := NewMisskey(base, token)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	me, err := api.Me(ctx)
	if err != nil {
		slog.Error("トークンの確認に失敗", "err", err)
		os.Exit(1)
	}
	slog.Info("起動", "bot", me.Username, "tz", time.Local.String())
	(&Bot{cfg: cfg, api: api, store: store, me: me}).Run(ctx)
}
