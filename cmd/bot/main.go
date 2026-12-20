package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"passwordbot/internal/config"
	"passwordbot/internal/password"
	"passwordbot/internal/settings"
	"passwordbot/internal/telegram"
)

var revision = "development"

func main() {
	if err := run(); err != nil {
		slog.Error("application stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	policyPath := flag.String("policy", "config/policy.json", "path to evaluation policy JSON")
	settingsPath := flag.String("settings", "data/users_settings.json", "path to user settings JSON")
	localBase := flag.String("test-api", "", "loopback test transport; never use real credentials")
	version := flag.Bool("version", false, "print build revision")
	flag.Parse()
	if *version {
		fmt.Println(revision)
		return nil
	}
	if *localBase == "" {
		if err := config.LoadDotEnv(".env"); err != nil {
			return err
		}
	}
	token := os.Getenv("TELEGRAM_BOT_TOKEN")
	if token == "" && *localBase == "" {
		return errors.New("TELEGRAM_BOT_TOKEN is required")
	}
	policyFile, e := os.Open(*policyPath) // #nosec G304 -- path is configured by the local operator
	if e != nil {
		return fmt.Errorf("open policy: %w", e)
	}
	raw, e := io.ReadAll(io.LimitReader(policyFile, (1<<20)+1))
	closeErr := policyFile.Close()
	if e != nil {
		return fmt.Errorf("read policy: %w", e)
	}
	if closeErr != nil {
		return closeErr
	}
	if len(raw) > 1<<20 {
		return errors.New("policy file exceeds 1 MiB")
	}
	p := password.DefaultPolicy()
	if e = json.Unmarshal(raw, &p); e != nil {
		return fmt.Errorf("decode policy: %w", e)
	}
	if e = p.Validate(); e != nil {
		return fmt.Errorf("validate policy: %w", e)
	}
	store, e := settings.Open(*settingsPath)
	if e != nil {
		return fmt.Errorf("open settings: %w", e)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	api := telegram.New(token)
	if *localBase != "" {
		api, e = telegram.NewLocal(*localBase)
		if e != nil {
			return e
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e = api.SetCommands(ctx); e != nil {
		logger.Warn("could not register Telegram commands", "error", e)
	}
	handler := telegram.NewHandler(api, store, p, logger)
	workers, err := telegram.NewWorkerPool(handler, 4, 100)
	if err != nil {
		return err
	}
	workers.Start(ctx)
	ready := false
	var offset int64
	delay := time.Second
	for ctx.Err() == nil {
		pollCtx, stop := context.WithTimeout(ctx, 30*time.Second)
		updates, e := api.Poll(pollCtx, offset)
		stop()
		if e != nil {
			if ctx.Err() != nil {
				break
			}
			logger.Warn("Telegram polling failed", "error", e)
			select {
			case <-ctx.Done():
			case <-time.After(delay):
			}
			if delay < 30*time.Second {
				delay *= 2
			}
			continue
		}
		delay = time.Second
		if !ready {
			logger.Info("bot ready", "revision", revision)
			ready = true
		}
		for _, u := range updates {
			if u.UpdateID < offset {
				continue
			}
			if err := workers.Dispatch(ctx, u); err != nil {
				break
			}
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
		}
	}
	return nil
}
