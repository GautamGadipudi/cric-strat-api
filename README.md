# Cric-Strat API

Simple Go backend API for managing cricket strategy: players, matches, and strategies.

## Requirements implemented
- Leaders can:
  - Add players
  - Assign roles: BATSMAN, BOWLER, WK, ALL_ROUNDER
- Users can:
  - Create matches with details: where, when (RFC3339), opponent
  - Select playing XI (max 11)
  - Create strategies per match:
    - Batting order (with role, e.g., Anchor/Finisher)
    - Bowling order
    - Powerplay bowlers
    - Field setup (key/value map)

## Run locally
- In-memory (no DB):
```bash
go run ./cmd/server
```
- With PostgreSQL (schema auto-created on startup):
```bash
export DATABASE_URL=postgres://postgres:postgres@localhost:5432/cricstrat?sslmode=disable
go run ./cmd/server
```
- Health check: `GET http://localhost:8080/health` → "ok"

## Docker / Compose
- Build and run Postgres + API:
```bash
make up
```
- Tail logs:
```bash
make logs
```
- Stop stack:
```bash
make down
```
- Compose details:
  - API: exposes 8080
  - Postgres: exposes 5432, default creds `postgres/postgres`, DB `cricstrat`

## Unit tests
Integration tests target a local Postgres test database and clean up before/after.

- Start Postgres via Compose (DB only):
```bash
docker compose up -d db
```
- Run tests (DB will be created if missing, schema auto-created by store):
```bash
TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/cricstrat_test?sslmode=disable go test ./...
```
- If `TEST_DATABASE_URL` is not set, tests default to `postgres://postgres:postgres@localhost:5432/cricstrat_test?sslmode=disable`.

### Coverage
- Summary to stdout:
```bash
make test
```
- Generate and open HTML report:
```bash
make test-html
open coverage.html
```

## API
Base URL: `http://localhost:8080`

### Health
- `GET /health` → 200 "ok"

### Players
- `POST /players`
  - Request:
  ```json
  { "name": "Virat Kohli", "roles": ["BATSMAN"] }
  ```
  - Response: 201 with created player
- `GET /players` → 200 list of players
- `GET /players/{playerID}` → 200 player or 404
- `POST /players/{playerID}/roles`
  - Request:
  ```json
  { "role": "WK" }
  ```
  - Response: 200 with updated player

### Matches
- `POST /matches`
  - Request:
  ```json
  {
    "where": "Eden Gardens",
    "when": "2025-10-10T14:00:00Z",
    "opponent": "Mumbai",
    "playingXI": ["<player-id>"]
  }
  ```
  - Notes: `when` must be RFC3339; `playingXI` max 11 valid player IDs
  - Response: 201 with created match
- `GET /matches/{matchID}` → 200 match or 404

### Strategy (per match)
- `POST /matches/{matchID}/strategy`
  - Request:
  ```json
  {
    "battingOrder": [ { "playerID": "<id>", "role": "Anchor" } ],
    "bowlingOrder": ["<id>", "<id>"],
    "powerplayBowlers": ["<id>"],
    "fieldSetup": {"slip": "Yes", "longOn": "No"}
  }
  ```
  - Response: 200 with upserted strategy
- `GET /matches/{matchID}/strategy` → 200 strategy or 404

## Makefile targets
- `make build` – build binary to `bin/cric-strat-api`
- `make run` – run locally (in-memory)
- `make docker-build` – build Docker image
- `make up` – start Postgres + API via Compose
- `make down` – stop and remove containers/volumes
- `make logs` – tail API logs 