package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/heph2/lorebound-print-studio/backend/internal/server"
)

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		client := http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://127.0.0.1:8080/api/health")
		if err != nil {
			log.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			log.Fatalf("unhealthy: HTTP %d", resp.StatusCode)
		}
		return
	}
	vips.Startup(&vips.Config{ConcurrencyLevel: 2, MaxCacheMem: 64 << 20, MaxCacheSize: 100})
	defer vips.Shutdown()
	s, err := server.New(env("DATA_DIR", "./data"), env("WEB_DIR", "../frontend/dist"), os.Getenv("APP_ORIGIN"))
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	h := &http.Server{Addr: env("LISTEN_ADDR", "127.0.0.1:8080"), Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = h.Shutdown(shutdown)
	}()
	log.Printf("Lorebound Print Studio %s listening on %s", server.Version, h.Addr)
	if err = h.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
