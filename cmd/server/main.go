package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gautamgadipudi/cric-strat-api/internal/api"
	"github.com/gautamgadipudi/cric-strat-api/internal/storage"
)

func main() {
	var store storage.Store
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s, err := storage.NewPostgresStore(ctx, dbURL)
		if err != nil {
			log.Fatalf("failed to initialize postgres store: %v", err)
		}
		log.Println("Using PostgreSQL store")
		store = s
	} else {
		log.Println("DATABASE_URL not set; using in-memory store")
		store = storage.NewInMemoryStore()
	}

	srv := api.NewServer(store)

	log.Println("Starting server on :8080")
	if err := http.ListenAndServe(":8080", srv.Router()); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
