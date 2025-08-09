package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/gautamgadipudi/cric-strat-api/internal/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type postgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, connString string) (Store, error) {
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		return nil, err
	}
	s := &postgresStore{pool: pool}
	if err := s.ensureSchema(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *postgresStore) ensureSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE EXTENSION IF NOT EXISTS "uuid-ossp";`,
		`CREATE TABLE IF NOT EXISTS players (
            id UUID PRIMARY KEY,
            name TEXT NOT NULL
        );`,
		`CREATE TABLE IF NOT EXISTS player_roles (
            player_id UUID NOT NULL REFERENCES players(id) ON DELETE CASCADE,
            role TEXT NOT NULL,
            PRIMARY KEY (player_id, role)
        );`,
		`CREATE TABLE IF NOT EXISTS matches (
            id UUID PRIMARY KEY,
            location TEXT NOT NULL,
            starts_at TIMESTAMPTZ NOT NULL,
            opponent TEXT NOT NULL,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );`,
		`CREATE TABLE IF NOT EXISTS match_players (
            match_id UUID NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
            player_id UUID NOT NULL REFERENCES players(id) ON DELETE RESTRICT,
            PRIMARY KEY (match_id, player_id)
        );`,
		`CREATE TABLE IF NOT EXISTS strategies (
            match_id UUID PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
            field_setup JSONB NOT NULL DEFAULT '{}'::jsonb,
            updated_at TIMESTAMPTZ NOT NULL
        );`,
		`CREATE TABLE IF NOT EXISTS strategy_batting (
            match_id UUID NOT NULL REFERENCES strategies(match_id) ON DELETE CASCADE,
            seq INT NOT NULL,
            player_id UUID NOT NULL REFERENCES players(id) ON DELETE RESTRICT,
            role TEXT NOT NULL,
            PRIMARY KEY (match_id, seq)
        );`,
		`CREATE TABLE IF NOT EXISTS strategy_bowling (
            match_id UUID NOT NULL REFERENCES strategies(match_id) ON DELETE CASCADE,
            seq INT NOT NULL,
            player_id UUID NOT NULL REFERENCES players(id) ON DELETE RESTRICT,
            PRIMARY KEY (match_id, seq)
        );`,
		`CREATE TABLE IF NOT EXISTS strategy_powerplay (
            match_id UUID NOT NULL REFERENCES strategies(match_id) ON DELETE CASCADE,
            seq INT NOT NULL,
            player_id UUID NOT NULL REFERENCES players(id) ON DELETE RESTRICT,
            PRIMARY KEY (match_id, seq)
        );`,
	}

	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// Players

func (s *postgresStore) CreatePlayer(ctx context.Context, name string, roles []models.Role) (*models.Player, error) {
	id := uuid.New()

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `INSERT INTO players (id, name) VALUES ($1, $2)`, id, name); err != nil {
		return nil, err
	}

	// Dedup valid roles
	roleSet := map[models.Role]struct{}{}
	for _, r := range roles {
		if r == models.RoleBatsman || r == models.RoleBowler || r == models.RoleWicketKeeper || r == models.RoleAllRounder {
			roleSet[r] = struct{}{}
		}
	}
	if len(roleSet) > 0 {
		batch := &pgx.Batch{}
		for r := range roleSet {
			batch.Queue(`INSERT INTO player_roles (player_id, role) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, string(r))
		}
		br := tx.SendBatch(ctx, batch)
		if err := br.Close(); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// Build response
	outRoles := make([]models.Role, 0, len(roleSet))
	for r := range roleSet {
		outRoles = append(outRoles, r)
	}
	sort.Slice(outRoles, func(i, j int) bool { return outRoles[i] < outRoles[j] })
	p := &models.Player{ID: id.String(), Name: name, Roles: outRoles}
	return p, nil
}

func (s *postgresStore) AddRoleToPlayer(ctx context.Context, playerID string, role models.Role) (*models.Player, error) {
	if role != models.RoleBatsman && role != models.RoleBowler && role != models.RoleWicketKeeper && role != models.RoleAllRounder {
		return nil, errors.New("invalid role")
	}
	pid, err := uuid.Parse(playerID)
	if err != nil {
		return nil, errors.New("invalid player id")
	}

	cmd, err := s.pool.Exec(ctx, `INSERT INTO player_roles (player_id, role) VALUES ($1, $2) ON CONFLICT DO NOTHING`, pid, string(role))
	if err != nil {
		return nil, err
	}
	_ = cmd

	return s.GetPlayer(ctx, playerID)
}

func (s *postgresStore) GetPlayer(ctx context.Context, playerID string) (*models.Player, error) {
	pid, err := uuid.Parse(playerID)
	if err != nil {
		return nil, errors.New("invalid player id")
	}
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM players WHERE id = $1`, pid).Scan(&name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("player not found")
		}
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `SELECT role FROM player_roles WHERE player_id = $1 ORDER BY role`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []models.Role{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		roles = append(roles, models.Role(r))
	}

	return &models.Player{ID: pid.String(), Name: name, Roles: roles}, nil
}

func (s *postgresStore) ListPlayers(ctx context.Context) ([]*models.Player, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM players ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	players := []*models.Player{}
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		// Fetch roles for each player
		rrows, err := s.pool.Query(ctx, `SELECT role FROM player_roles WHERE player_id = $1 ORDER BY role`, id)
		if err != nil {
			return nil, err
		}
		roles := []models.Role{}
		for rrows.Next() {
			var r string
			if err := rrows.Scan(&r); err != nil {
				rrows.Close()
				return nil, err
			}
			roles = append(roles, models.Role(r))
		}
		rrows.Close()
		players = append(players, &models.Player{ID: id.String(), Name: name, Roles: roles})
	}
	return players, nil
}

// Matches

func (s *postgresStore) CreateMatch(ctx context.Context, where, whenISO, opponent string, playingXI []string) (*models.Match, error) {
	if where == "" || whenISO == "" || opponent == "" {
		return nil, errors.New("where, when, and opponent are required")
	}
	t, err := time.Parse(time.RFC3339, whenISO)
	if err != nil {
		return nil, errors.New("when must be RFC3339 timestamp")
	}
	if len(playingXI) > 11 {
		return nil, errors.New("playing XI cannot exceed 11 players")
	}

	// Validate players exist
	uuids := make([]uuid.UUID, 0, len(playingXI))
	for _, id := range playingXI {
		pid, err := uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("invalid player id: %s", id)
		}
		uuids = append(uuids, pid)
	}

	var found int
	if len(uuids) > 0 {
		if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM players WHERE id = ANY($1)`, uuids).Scan(&found); err != nil {
			return nil, err
		}
		if found != len(uuids) {
			return nil, errors.New("playing XI contains unknown player IDs")
		}
	}

	id := uuid.New()

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `INSERT INTO matches (id, location, starts_at, opponent, created_at) VALUES ($1, $2, $3, $4, $5)`, id, where, t, opponent, time.Now().UTC()); err != nil {
		return nil, err
	}

	if len(uuids) > 0 {
		batch := &pgx.Batch{}
		for _, pid := range uuids {
			batch.Queue(`INSERT INTO match_players (match_id, player_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, pid)
		}
		br := tx.SendBatch(ctx, batch)
		if err := br.Close(); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	m := &models.Match{
		ID:        id.String(),
		Where:     where,
		When:      t,
		Opponent:  opponent,
		PlayingXI: []string{},
		CreatedAt: time.Now().UTC(),
	}
	for _, pid := range uuids {
		m.PlayingXI = append(m.PlayingXI, pid.String())
	}
	return m, nil
}

func (s *postgresStore) GetMatch(ctx context.Context, matchID string) (*models.Match, error) {
	mid, err := uuid.Parse(matchID)
	if err != nil {
		return nil, errors.New("invalid match id")
	}
	var where, opponent string
	var when time.Time
	var created time.Time
	if err := s.pool.QueryRow(ctx, `SELECT location, starts_at, opponent, created_at FROM matches WHERE id = $1`, mid).Scan(&where, &when, &opponent, &created); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("match not found")
		}
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `SELECT player_id FROM match_players WHERE match_id = $1 ORDER BY player_id`, mid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	xi := []string{}
	for rows.Next() {
		var pid uuid.UUID
		if err := rows.Scan(&pid); err != nil {
			return nil, err
		}
		xi = append(xi, pid.String())
	}

	return &models.Match{ID: mid.String(), Where: where, When: when, Opponent: opponent, PlayingXI: xi, CreatedAt: created}, nil
}

// Strategy

func (s *postgresStore) CreateOrUpdateStrategy(ctx context.Context, matchID string, batting []models.BattingAssignment, bowling []string, powerplay []string, field map[string]string) (*models.Strategy, error) {
	mid, err := uuid.Parse(matchID)
	if err != nil {
		return nil, errors.New("invalid match id")
	}

	// Validate players exist
	for _, ba := range batting {
		if _, err := uuid.Parse(ba.PlayerID); err != nil {
			return nil, fmt.Errorf("invalid player id in batting: %s", ba.PlayerID)
		}
	}
	for _, id := range bowling {
		if _, err := uuid.Parse(id); err != nil {
			return nil, fmt.Errorf("invalid player id in bowling: %s", id)
		}
	}
	for _, id := range powerplay {
		if _, err := uuid.Parse(id); err != nil {
			return nil, fmt.Errorf("invalid player id in powerplay: %s", id)
		}
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updated := time.Now().UTC()

	fieldJSON, err := json.Marshal(field)
	if err != nil {
		return nil, err
	}

	// Upsert strategies row
	if _, err := tx.Exec(ctx, `INSERT INTO strategies (match_id, field_setup, updated_at) VALUES ($1, $2::jsonb, $3)
        ON CONFLICT (match_id) DO UPDATE SET field_setup = EXCLUDED.field_setup, updated_at = EXCLUDED.updated_at`, mid, fieldJSON, updated); err != nil {
		return nil, err
	}

	// Clear existing sequences
	if _, err := tx.Exec(ctx, `DELETE FROM strategy_batting WHERE match_id = $1`, mid); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM strategy_bowling WHERE match_id = $1`, mid); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM strategy_powerplay WHERE match_id = $1`, mid); err != nil {
		return nil, err
	}

	// Insert batting order
	if len(batting) > 0 {
		batch := &pgx.Batch{}
		for i, ba := range batting {
			pid, _ := uuid.Parse(ba.PlayerID)
			batch.Queue(`INSERT INTO strategy_batting (match_id, seq, player_id, role) VALUES ($1, $2, $3, $4)`, mid, i, pid, ba.Role)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return nil, err
		}
	}

	// Insert bowling order
	if len(bowling) > 0 {
		batch := &pgx.Batch{}
		for i, id := range bowling {
			pid, _ := uuid.Parse(id)
			batch.Queue(`INSERT INTO strategy_bowling (match_id, seq, player_id) VALUES ($1, $2, $3)`, mid, i, pid)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return nil, err
		}
	}

	// Insert powerplay bowlers
	if len(powerplay) > 0 {
		batch := &pgx.Batch{}
		for i, id := range powerplay {
			pid, _ := uuid.Parse(id)
			batch.Queue(`INSERT INTO strategy_powerplay (match_id, seq, player_id) VALUES ($1, $2, $3)`, mid, i, pid)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	strat := &models.Strategy{
		MatchID:          mid.String(),
		BattingOrder:     batting,
		BowlingOrder:     bowling,
		PowerplayBowlers: powerplay,
		FieldSetup:       field,
		UpdatedAt:        updated,
	}
	return strat, nil
}

func (s *postgresStore) GetStrategy(ctx context.Context, matchID string) (*models.Strategy, error) {
	mid, err := uuid.Parse(matchID)
	if err != nil {
		return nil, errors.New("invalid match id")
	}

	var fieldJSON []byte
	var updated time.Time
	if err := s.pool.QueryRow(ctx, `SELECT field_setup, updated_at FROM strategies WHERE match_id = $1`, mid).Scan(&fieldJSON, &updated); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("strategy not found")
		}
		return nil, err
	}
	field := map[string]string{}
	if len(fieldJSON) > 0 {
		if err := json.Unmarshal(fieldJSON, &field); err != nil {
			return nil, err
		}
	}

	// Batting order
	bRows, err := s.pool.Query(ctx, `SELECT player_id, role FROM strategy_batting WHERE match_id = $1 ORDER BY seq`, mid)
	if err != nil {
		return nil, err
	}
	batting := []models.BattingAssignment{}
	for bRows.Next() {
		var pid uuid.UUID
		var role string
		if err := bRows.Scan(&pid, &role); err != nil {
			bRows.Close()
			return nil, err
		}
		batting = append(batting, models.BattingAssignment{PlayerID: pid.String(), Role: role})
	}
	bRows.Close()

	// Bowling order
	bowlRows, err := s.pool.Query(ctx, `SELECT player_id FROM strategy_bowling WHERE match_id = $1 ORDER BY seq`, mid)
	if err != nil {
		return nil, err
	}
	bowling := []string{}
	for bowlRows.Next() {
		var pid uuid.UUID
		if err := bowlRows.Scan(&pid); err != nil {
			bowlRows.Close()
			return nil, err
		}
		bowling = append(bowling, pid.String())
	}
	bowlRows.Close()

	// Powerplay
	ppRows, err := s.pool.Query(ctx, `SELECT player_id FROM strategy_powerplay WHERE match_id = $1 ORDER BY seq`, mid)
	if err != nil {
		return nil, err
	}
	powerplay := []string{}
	for ppRows.Next() {
		var pid uuid.UUID
		if err := ppRows.Scan(&pid); err != nil {
			ppRows.Close()
			return nil, err
		}
		powerplay = append(powerplay, pid.String())
	}
	ppRows.Close()

	return &models.Strategy{MatchID: mid.String(), BattingOrder: batting, BowlingOrder: bowling, PowerplayBowlers: powerplay, FieldSetup: field, UpdatedAt: updated}, nil
}
