// Command server runs the ledger API and serves the Vue web client.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"duebook/internal/api"
	"duebook/internal/fx"
	"duebook/internal/mailer"
	"duebook/internal/ratelimit"
	"duebook/internal/scheduler"
	"duebook/internal/store"
)

func main() {
	addr := env("ADDR", ":8080")
	dbPath := env("DB_PATH", "./data/ledger.db")
	token := env("API_TOKEN", "")
	webDir := env("WEB_DIR", "./web")

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		log.Fatalf("create data directory: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer func() {
		if cerr := st.Close(); cerr != nil {
			log.Printf("close store: %v", cerr)
		}
	}()

	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	if err := st.Seed(ctx); err != nil {
		log.Fatalf("seed: %v", err)
	}

	refreshEvery := durationEnv("FX_REFRESH_INTERVAL", 6*time.Hour)
	refresher := fx.NewRefresher(st, fx.NewClient(env("FX_BASE_URL", "")), refreshEvery)

	var reminderSender mailer.Sender
	var authSender mailer.Sender = mailer.NewLog()
	emailTo := env("REMINDER_EMAIL_TO", "")
	if host := env("SMTP_HOST", ""); host != "" {
		smtpSender := mailer.NewSMTP(mailer.SMTPConfig{
			Host: host,
			Port: env("SMTP_PORT", "587"),
			User: env("SMTP_USER", ""),
			Pass: env("SMTP_PASS", ""),
			From: env("SMTP_FROM", ""),
		})
		authSender = smtpSender
		reminderSender = smtpSender
		if emailTo != "" {
			log.Printf("reminder email fallback recipient: %s", emailTo)
		}
		log.Printf("reminder email enabled per user via %s", host)
	} else {
		log.Printf("SMTP_HOST is empty; password recovery emails are written to the server log")
	}

	sched := scheduler.New(st, refresher, reminderSender, emailTo, log.Default(),
		durationEnv("REMINDER_INTERVAL", 30*time.Second), refreshEvery)
	loopCtx, stopLoops := context.WithCancel(context.Background())
	defer stopLoops()
	go sched.Run(loopCtx)

	rateLimit := intEnv("RATE_LIMIT_PER_MIN", 120)
	apiServer := api.New(st, token, webDir, refresher)
	apiServer.SetReminderRunner(sched)
	apiServer.SetRateLimiter(ratelimit.New(rateLimit, time.Minute), rateLimit)
	apiServer.SetTrustedProxies(splitCSV(env("TRUSTED_PROXIES", "")))
	apiServer.SetExposeResetToken(os.Getenv("EXPOSE_RESET_TOKEN") == "1")
	apiServer.SetMailer(authSender)
	log.Printf("rate limit: %d requests/minute per token", rateLimit)
	if token == "" {
		log.Printf("API_TOKEN is empty; first-run setup is required in the browser")
	} else {
		log.Printf("legacy bootstrap token enabled for scripts and migrations")
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("listening on %s (db=%s, web=%s)", addr, dbPath, webDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	stopLoops()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		log.Printf("invalid %s=%q, using %s", key, raw, fallback)
		return fallback
	}
	return d
}

func intEnv(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		log.Printf("invalid %s=%q, using %d", key, raw, fallback)
		return fallback
	}
	return v
}
