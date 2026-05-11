package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"github.com/ikermy/capabilities-service/internal/app"
	"github.com/ikermy/capabilities-service/internal/config"
)

func main() {
	cfg := config.Load()

	// Create top-level context to propagate shutdown
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	application := app.BuildAPIApp(ctx, cfg)
	defer application.Close()

	log.Printf("Starting Capabilities Verification Service (BFF-centric) on port %s", cfg.Port)
	if err := application.Run(ctx); err != nil {
		log.Fatalf("server stopped with error: %v", err)
	}
}

