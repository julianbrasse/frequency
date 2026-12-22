package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/julianbrasse/frequency/internal/api"
	"github.com/julianbrasse/frequency/internal/auth"
	"github.com/julianbrasse/frequency/internal/feeds"
	"github.com/julianbrasse/frequency/internal/media"
	"github.com/julianbrasse/frequency/internal/model"
	"github.com/julianbrasse/frequency/internal/store"
	"github.com/julianbrasse/frequency/web"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dbPath := flag.String("db", "data/frequency.db", "SQLite database path")
	uploadDir := flag.String("uploads", "data/uploads", "Uploaded media directory")
	verifyUser := flag.String("verify-user", "", "CLI: promote handle to VERIFIED tier and exit")
	verifyLabel := flag.String("verify-label", "Verified Contributor", "CLI: label used with -verify-user")
	takedownID := flag.String("takedown", "", "CLI: delete event ID and its uploaded files and exit")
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

	// Operator CLI: verify user handle
	if *verifyUser != "" {
		if err := st.SetUserTier(context.Background(), *verifyUser, model.AuthorTierVerified, *verifyLabel); err != nil {
			log.Fatalf("verify-user failed: %v", err)
		}
		log.Printf("User %q promoted to VERIFIED (%s)", *verifyUser, *verifyLabel)
		return
	}

	// Operator CLI: takedown event + local media blobs
	if *takedownID != "" {
		ev, err := st.DeleteEvent(context.Background(), *takedownID)
		if err != nil {
			log.Fatalf("takedown failed: %v", err)
		}
		for _, m := range ev.Media {
			if name := filepath.Base(m.URL); name != "" && name != "." {
				_ = os.Remove(filepath.Join(*uploadDir, name))
			}
		}
		log.Printf("Removed event %q and %d media attachment(s)", ev.ID, len(ev.Media))
		return
	}

	secret := loadOrCreateSecret(filepath.Join(filepath.Dir(*dbPath), ".secret"))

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

// loadOrCreateSecret reads FREQUENCY_SECRET from env, or persists a 32-byte key in data/.secret (0600)
// so Passkey sessions survive server restarts without manual configuration.
func loadOrCreateSecret(path string) []byte {
	if env := strings.TrimSpace(os.Getenv("FREQUENCY_SECRET")); len(env) >= 16 {
		return []byte(env)
	}
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return []byte(strings.TrimSpace(string(b)))
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	hexKey := hex.EncodeToString(raw)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(hexKey+"\n"), 0o600)
	return []byte(hexKey)
}
