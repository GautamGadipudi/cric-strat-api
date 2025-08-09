package storage

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/gautamgadipudi/cric-strat-api/internal/models"
	"github.com/google/uuid"
)

type Store interface {
	// Players
	CreatePlayer(ctx context.Context, name string, roles []models.Role) (*models.Player, error)
	AddRoleToPlayer(ctx context.Context, playerID string, role models.Role) (*models.Player, error)
	GetPlayer(ctx context.Context, playerID string) (*models.Player, error)
	ListPlayers(ctx context.Context) ([]*models.Player, error)

	// Matches
	CreateMatch(ctx context.Context, where, whenISO, opponent string, playingXI []string) (*models.Match, error)
	GetMatch(ctx context.Context, matchID string) (*models.Match, error)

	// Strategy
	CreateOrUpdateStrategy(ctx context.Context, matchID string, batting []models.BattingAssignment, bowling []string, powerplay []string, field map[string]string) (*models.Strategy, error)
	GetStrategy(ctx context.Context, matchID string) (*models.Strategy, error)
}

type inMemoryStore struct {
	mu         sync.RWMutex
	players    map[string]*models.Player
	matches    map[string]*models.Match
	strategies map[string]*models.Strategy // key: matchID
}

func NewInMemoryStore() Store {
	return &inMemoryStore{
		players:    make(map[string]*models.Player),
		matches:    make(map[string]*models.Match),
		strategies: make(map[string]*models.Strategy),
	}
}

// Players

func (s *inMemoryStore) CreatePlayer(ctx context.Context, name string, roles []models.Role) (*models.Player, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := uuid.NewString()
	// Dedup roles
	roleSet := map[models.Role]struct{}{}
	for _, r := range roles {
		if r != models.RoleBatsman && r != models.RoleBowler && r != models.RoleWicketKeeper && r != models.RoleAllRounder {
			continue
		}
		roleSet[r] = struct{}{}
	}
	dedupRoles := make([]models.Role, 0, len(roleSet))
	for r := range roleSet {
		dedupRoles = append(dedupRoles, r)
	}
	sort.Slice(dedupRoles, func(i, j int) bool { return dedupRoles[i] < dedupRoles[j] })

	p := &models.Player{ID: id, Name: name, Roles: dedupRoles}
	s.players[id] = p
	return p, nil
}

func (s *inMemoryStore) AddRoleToPlayer(ctx context.Context, playerID string, role models.Role) (*models.Player, error) {
	if role != models.RoleBatsman && role != models.RoleBowler && role != models.RoleWicketKeeper && role != models.RoleAllRounder {
		return nil, errors.New("invalid role")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.players[playerID]
	if !ok {
		return nil, errors.New("player not found")
	}
	for _, r := range p.Roles {
		if r == role {
			return p, nil
		}
	}
	p.Roles = append(p.Roles, role)
	sort.Slice(p.Roles, func(i, j int) bool { return p.Roles[i] < p.Roles[j] })
	return p, nil
}

func (s *inMemoryStore) GetPlayer(ctx context.Context, playerID string) (*models.Player, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.players[playerID]
	if !ok {
		return nil, errors.New("player not found")
	}
	return p, nil
}

func (s *inMemoryStore) ListPlayers(ctx context.Context) ([]*models.Player, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*models.Player, 0, len(s.players))
	for _, p := range s.players {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Matches

func (s *inMemoryStore) CreateMatch(ctx context.Context, where, whenISO, opponent string, playingXI []string) (*models.Match, error) {
	if where == "" || whenISO == "" || opponent == "" {
		return nil, errors.New("where, when, and opponent are required")
	}
	if len(playingXI) > 11 {
		return nil, errors.New("playing XI cannot exceed 11 players")
	}

	// Validate players exist and dedup
	s.mu.RLock()
	for _, id := range playingXI {
		if _, ok := s.players[id]; !ok {
			s.mu.RUnlock()
			return nil, errors.New("playing XI contains unknown player ID: " + id)
		}
	}
	s.mu.RUnlock()

	t, err := time.Parse(time.RFC3339, whenISO)
	if err != nil {
		return nil, errors.New("when must be RFC3339 timestamp")
	}

	match := &models.Match{
		ID:        uuid.NewString(),
		Where:     where,
		When:      t,
		Opponent:  opponent,
		PlayingXI: append([]string(nil), playingXI...),
		CreatedAt: time.Now().UTC(),
	}

	s.mu.Lock()
	s.matches[match.ID] = match
	s.mu.Unlock()

	return match, nil
}

func (s *inMemoryStore) GetMatch(ctx context.Context, matchID string) (*models.Match, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.matches[matchID]
	if !ok {
		return nil, errors.New("match not found")
	}
	return m, nil
}

// Strategy

func (s *inMemoryStore) CreateOrUpdateStrategy(ctx context.Context, matchID string, batting []models.BattingAssignment, bowling []string, powerplay []string, field map[string]string) (*models.Strategy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.matches[matchID]; !ok {
		return nil, errors.New("match not found")
	}

	// Validate players
	for _, ba := range batting {
		if _, ok := s.players[ba.PlayerID]; !ok {
			return nil, errors.New("batting order contains unknown player ID: " + ba.PlayerID)
		}
	}
	for _, id := range bowling {
		if _, ok := s.players[id]; !ok {
			return nil, errors.New("bowling order contains unknown player ID: " + id)
		}
	}
	for _, id := range powerplay {
		if _, ok := s.players[id]; !ok {
			return nil, errors.New("powerplay bowlers contains unknown player ID: " + id)
		}
	}

	strat := &models.Strategy{
		MatchID:          matchID,
		BattingOrder:     append([]models.BattingAssignment(nil), batting...),
		BowlingOrder:     append([]string(nil), bowling...),
		PowerplayBowlers: append([]string(nil), powerplay...),
		FieldSetup:       map[string]string{},
		UpdatedAt:        time.Now().UTC(),
	}
	for k, v := range field {
		strat.FieldSetup[k] = v
	}

	s.strategies[matchID] = strat
	return strat, nil
}

func (s *inMemoryStore) GetStrategy(ctx context.Context, matchID string) (*models.Strategy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	strat, ok := s.strategies[matchID]
	if !ok {
		return nil, errors.New("strategy not found")
	}
	return strat, nil
}
