package main

import (
	"context"
	"crypto/rand"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/julianbrasse/frequency/internal/api"
	"github.com/julianbrasse/frequency/internal/auth"
	"github.com/julianbrasse/frequency/internal/feeds"
	"github.com/julianbrasse/frequency/internal/media"
	"github.com/julianbrasse/frequency/internal/store"
	"github.com/julianbrasse/frequency/web"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dbPath := flag.String("db", "data/frequency.db", "SQLite database path")
	uploadDir := flag.String("uploads", "data/uploads", "Uploaded media directory")
	flag.Parse()

	if envAddr := os.Getenv("FREQUENCY_ADDR"); envAddr != "" {
		*addr = envAddr
	}
	if envDB := os.Getenv("FREQUENCY_DB"); envDB != "" {
		*dbPath = envDB
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	secret := []byte(os.Getenv("FREQUENCY_SECRET"))
	if len(secret) < 16 {
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
	}

	rpID := os.Getenv("FREQUENCY_RP_ID")
	var rpOrigins []string
	if raw := os.Getenv("FREQUENCY_RP_ORIGINS"); raw != "" {
		for _, o := range strings.Split(raw, ",") {
			if t := strings.TrimSpace(o); t != "" {
				rpOrigins = append(rpOrigins, t)
			}
		}
	}

	authSvc, err := auth.NewService(st, rpID, rpOrigins, secret)
	if err != nil {
		log.Fatalf("failed to init passkey auth: %v", err)
	}
	antiBot := auth.NewAntiBot(secret, 16)
	mediaProc, err := media.NewProcessor(*uploadDir)
	if err != nil {
		log.Fatalf("failed to init media processor: %v", err)
	}

	sseHub := api.NewSSEHub()
	scheduler := feeds.NewScheduler(st, feeds.DefaultConnectors(), func(feedID string, count int) {
		sseHub.Broadcast("feed_updated", map[string]any{
			"feed_id":   feedID,
			"count":     count,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		})
	})

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	scheduler.Start(ctx)

	srv := api.NewServer(st, sseHub, web.FS()).WithCommunity(authSvc, antiBot, mediaProc, *uploadDir)
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Frequency V1 listening on http://localhost%s (db=%s, uploads=%s)", *addr, *dbPath, *uploadDir)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down Frequency...")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	_ = httpServer.Shutdown(shutCtx)
}
