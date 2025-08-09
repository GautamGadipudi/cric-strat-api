package api

import (
	"encoding/json"
	"net/http"

	"github.com/gautamgadipudi/cric-strat-api/internal/models"
	"github.com/gautamgadipudi/cric-strat-api/internal/storage"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Server struct {
	router *chi.Mux
	store  storage.Store
}

func NewServer(store storage.Store) *Server {
	s := &Server{router: chi.NewRouter(), store: store}
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)

	s.router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	s.router.Route("/players", func(r chi.Router) {
		r.Post("/", s.handleCreatePlayer)
		r.Get("/", s.handleListPlayers)
		r.Route("/{playerID}", func(r chi.Router) {
			r.Get("/", s.handleGetPlayer)
			r.Post("/roles", s.handleAddRoleToPlayer)
		})
	})

	s.router.Route("/matches", func(r chi.Router) {
		r.Post("/", s.handleCreateMatch)
		r.Route("/{matchID}", func(r chi.Router) {
			r.Get("/", s.handleGetMatch)
			r.Post("/strategy", s.handleCreateOrUpdateStrategy)
			r.Get("/strategy", s.handleGetStrategy)
		})
	})

	return s
}

func (s *Server) Router() http.Handler { return s.router }

// Utility
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// Handlers

type createPlayerRequest struct {
	Name  string        `json:"name"`
	Roles []models.Role `json:"roles"`
}

func (s *Server) handleCreatePlayer(w http.ResponseWriter, r *http.Request) {
	var req createPlayerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	player, err := s.store.CreatePlayer(r.Context(), req.Name, req.Roles)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, player)
}

func (s *Server) handleListPlayers(w http.ResponseWriter, r *http.Request) {
	players, err := s.store.ListPlayers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, players)
}

func (s *Server) handleGetPlayer(w http.ResponseWriter, r *http.Request) {
	playerID := chi.URLParam(r, "playerID")
	player, err := s.store.GetPlayer(r.Context(), playerID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, player)
}

type addRoleRequest struct {
	Role models.Role `json:"role"`
}

func (s *Server) handleAddRoleToPlayer(w http.ResponseWriter, r *http.Request) {
	playerID := chi.URLParam(r, "playerID")
	var req addRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Role == "" {
		writeError(w, http.StatusBadRequest, "role is required")
		return
	}
	player, err := s.store.AddRoleToPlayer(r.Context(), playerID, req.Role)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, player)
}

type createMatchRequest struct {
	Where     string   `json:"where"`
	When      string   `json:"when"` // ISO8601
	Opponent  string   `json:"opponent"`
	PlayingXI []string `json:"playingXI"`
}

func (s *Server) handleCreateMatch(w http.ResponseWriter, r *http.Request) {
	var req createMatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	match, err := s.store.CreateMatch(r.Context(), req.Where, req.When, req.Opponent, req.PlayingXI)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, match)
}

func (s *Server) handleGetMatch(w http.ResponseWriter, r *http.Request) {
	matchID := chi.URLParam(r, "matchID")
	match, err := s.store.GetMatch(r.Context(), matchID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, match)
}

type createStrategyRequest struct {
	BattingOrder     []models.BattingAssignment `json:"battingOrder"`
	BowlingOrder     []string                   `json:"bowlingOrder"`
	PowerplayBowlers []string                   `json:"powerplayBowlers"`
	FieldSetup       map[string]string          `json:"fieldSetup"`
}

func (s *Server) handleCreateOrUpdateStrategy(w http.ResponseWriter, r *http.Request) {
	matchID := chi.URLParam(r, "matchID")
	var req createStrategyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	strat, err := s.store.CreateOrUpdateStrategy(r.Context(), matchID, req.BattingOrder, req.BowlingOrder, req.PowerplayBowlers, req.FieldSetup)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, strat)
}

func (s *Server) handleGetStrategy(w http.ResponseWriter, r *http.Request) {
	matchID := chi.URLParam(r, "matchID")
	strat, err := s.store.GetStrategy(r.Context(), matchID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, strat)
}
