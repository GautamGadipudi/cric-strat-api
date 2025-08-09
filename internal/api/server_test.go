package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gautamgadipudi/cric-strat-api/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	testDBURL string
)

// TestMain sets up a clean test database, runs tests, and then truncates tables.
func TestMain(m *testing.M) {
	testDBURL = os.Getenv("TEST_DATABASE_URL")
	if testDBURL == "" {
		testDBURL = "postgres://postgres:postgres@localhost:5432/cricstrat_test?sslmode=disable"
	}

	if err := ensureTestDatabase(testDBURL); err != nil {
		fmt.Fprintf(os.Stderr, "failed to ensure test database: %v\n", err)
		os.Exit(1)
	}

	// Initialize schema by constructing the Postgres store
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := storage.NewPostgresStore(ctx, testDBURL); err != nil {
		fmt.Fprintf(os.Stderr, "failed to init schema: %v\n", err)
		os.Exit(1)
	}

	// Clean DB before running
	if err := truncateAll(testDBURL); err != nil {
		fmt.Fprintf(os.Stderr, "failed to truncate before tests: %v\n", err)
		os.Exit(1)
	}

	code := m.Run()

	// Cleanup after
	if err := truncateAll(testDBURL); err != nil {
		fmt.Fprintf(os.Stderr, "failed to truncate after tests: %v\n", err)
		// continue
	}
	os.Exit(code)
}

func ensureTestDatabase(dsn string) error {
	u, err := url.Parse(dsn)
	if err != nil {
		return err
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		return fmt.Errorf("no database name in DSN path")
	}

	// Try connect to test DB with a ping; if reachable, we're done
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if pool, err := pgxpool.New(ctx, dsn); err == nil {
		defer pool.Close()
		if err := pool.Ping(ctx); err == nil {
			return nil
		}
	}

	// Connect to admin DB
	u.Path = "/postgres"
	adminDSN := u.String()
	adminCtx, adminCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer adminCancel()
	adminPool, err := pgxpool.New(adminCtx, adminDSN)
	if err != nil {
		return fmt.Errorf("connect admin db: %w", err)
	}
	defer adminPool.Close()

	// Create test database if not exists
	_, err = adminPool.Exec(adminCtx, fmt.Sprintf("CREATE DATABASE %s", pqQuoteIdentifier(dbName)))
	if err != nil && !strings.Contains(err.Error(), "already exists") {
		return fmt.Errorf("create test database: %w", err)
	}
	return nil
}

func pqQuoteIdentifier(id string) string {
	return "\"" + strings.ReplaceAll(id, "\"", "\"\"") + "\""
}

func truncateAll(dsn string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Discover existing public tables to avoid errors on missing relations
	rows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type='BASE TABLE'`)
	if err != nil {
		return err
	}
	tables := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		tables = append(tables, t)
	}
	rows.Close()
	if len(tables) == 0 {
		return nil
	}

	// Order-sensitive truncation
	desired := []string{"strategy_batting", "strategy_bowling", "strategy_powerplay", "strategies", "match_players", "matches", "player_roles", "players"}
	existingSet := map[string]bool{}
	for _, t := range tables {
		existingSet[t] = true
	}
	orderedExisting := []string{}
	for _, t := range desired {
		if existingSet[t] {
			orderedExisting = append(orderedExisting, pqQuoteIdentifier(t))
		}
	}
	if len(orderedExisting) == 0 {
		return nil
	}

	stmt := fmt.Sprintf("TRUNCATE %s RESTART IDENTITY CASCADE;", strings.Join(orderedExisting, ", "))
	if _, err := pool.Exec(ctx, stmt); err != nil {
		// As a fallback, try individual truncates to get as far as possible
		for _, t := range orderedExisting {
			_, _ = pool.Exec(ctx, fmt.Sprintf("TRUNCATE %s RESTART IDENTITY CASCADE;", t))
		}
	}
	return nil
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	store, err := storage.NewPostgresStore(ctx, testDBURL)
	if err != nil {
		t.Fatalf("init store: %v", err)
	}
	// Ensure clean tables for each test
	if err := truncateAll(testDBURL); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return NewServer(store)
}

func doJSON(t *testing.T, method, path string, body any, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestHealth(t *testing.T) {
	srv := newTestServer(t)
	rr := doJSON(t, http.MethodGet, "/health", nil, srv.Router())
	if rr.Code != http.StatusOK || strings.TrimSpace(rr.Body.String()) != "ok" {
		t.Fatalf("health expected 200 ok, got %d, body=%q", rr.Code, rr.Body.String())
	}
}

func TestPlayersEndpoints(t *testing.T) {
	srv := newTestServer(t)

	// Create player
	rr := doJSON(t, http.MethodPost, "/players/", map[string]any{"name": "Player One", "roles": []string{"BATSMAN"}}, srv.Router())
	if rr.Code != http.StatusCreated {
		t.Fatalf("create player: code=%d body=%s", rr.Code, rr.Body.String())
	}
	var p1 map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &p1)
	id := p1["id"].(string)

	// Get player
	rr = doJSON(t, http.MethodGet, "/players/"+id+"/", nil, srv.Router())
	if rr.Code != http.StatusOK {
		t.Fatalf("get player: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Add role
	rr = doJSON(t, http.MethodPost, "/players/"+id+"/roles", map[string]string{"role": "WK"}, srv.Router())
	if rr.Code != http.StatusOK {
		t.Fatalf("add role: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// List players
	rr = doJSON(t, http.MethodGet, "/players/", nil, srv.Router())
	if rr.Code != http.StatusOK {
		t.Fatalf("list players: code=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestMatchesAndStrategyFlow(t *testing.T) {
	srv := newTestServer(t)

	// Create two players
	pIDs := make([]string, 0, 2)
	for _, name := range []string{"P1", "P2"} {
		rr := doJSON(t, http.MethodPost, "/players/", map[string]any{"name": name, "roles": []string{"BATSMAN", "BOWLER"}}, srv.Router())
		if rr.Code != http.StatusCreated {
			t.Fatalf("create player %s: code=%d body=%s", name, rr.Code, rr.Body.String())
		}
		var p map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &p)
		pIDs = append(pIDs, p["id"].(string))
	}

	// Create match
	when := time.Now().Add(1 * time.Hour).UTC().Format(time.RFC3339)
	matchReq := map[string]any{
		"where":     "Local Ground",
		"when":      when,
		"opponent":  "Rivals",
		"playingXI": pIDs,
	}
	rr := doJSON(t, http.MethodPost, "/matches/", matchReq, srv.Router())
	if rr.Code != http.StatusCreated {
		t.Fatalf("create match: code=%d body=%s", rr.Code, rr.Body.String())
	}
	var m map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &m)
	matchID := m["id"].(string)

	// Get match
	rr = doJSON(t, http.MethodGet, "/matches/"+matchID+"/", nil, srv.Router())
	if rr.Code != http.StatusOK {
		t.Fatalf("get match: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Create strategy
	stratReq := map[string]any{
		"battingOrder":     []map[string]any{{"playerID": pIDs[0], "role": "Anchor"}, {"playerID": pIDs[1], "role": "Finisher"}},
		"bowlingOrder":     []string{pIDs[1], pIDs[0]},
		"powerplayBowlers": []string{pIDs[1]},
		"fieldSetup":       map[string]string{"slip": "Yes", "longOn": "No"},
	}
	rr = doJSON(t, http.MethodPost, "/matches/"+matchID+"/strategy", stratReq, srv.Router())
	if rr.Code != http.StatusOK {
		t.Fatalf("create strategy: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Get strategy
	rr = doJSON(t, http.MethodGet, "/matches/"+matchID+"/strategy", nil, srv.Router())
	if rr.Code != http.StatusOK {
		t.Fatalf("get strategy: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Basic decode check
	var strat map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &strat)
	if strat["matchID"].(string) != matchID {
		t.Fatalf("strategy matchID mismatch")
	}
}
