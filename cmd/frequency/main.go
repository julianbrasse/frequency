package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/julianbrasse/frequency/internal/api"
	"github.com/julianbrasse/frequency/internal/feeds"
	"github.com/julianbrasse/frequency/internal/store"
	"github.com/julianbrasse/frequency/web"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dbPath := flag.String("db", "data/frequency.db", "SQLite database path")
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

	srv := api.NewServer(st, sseHub, web.FS())
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Frequency V1 listening on http://localhost%s (db=%s)", *addr, *dbPath)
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
