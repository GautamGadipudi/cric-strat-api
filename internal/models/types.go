package models

import "time"

type Role string

const (
	RoleBatsman      Role = "BATSMAN"
	RoleBowler       Role = "BOWLER"
	RoleWicketKeeper Role = "WK"
	RoleAllRounder   Role = "ALL_ROUNDER"
)

type Player struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Roles []Role `json:"roles"`
}

type Match struct {
	ID        string    `json:"id"`
	Where     string    `json:"where"`
	When      time.Time `json:"when"`
	Opponent  string    `json:"opponent"`
	PlayingXI []string  `json:"playingXI"`
	CreatedAt time.Time `json:"createdAt"`
}

type BattingAssignment struct {
	PlayerID string `json:"playerID"`
	Role     string `json:"role"` // e.g., Anchor, Finisher, Aggressor
}

type Strategy struct {
	MatchID          string              `json:"matchID"`
	BattingOrder     []BattingAssignment `json:"battingOrder"`
	BowlingOrder     []string            `json:"bowlingOrder"`
	PowerplayBowlers []string            `json:"powerplayBowlers"`
	FieldSetup       map[string]string   `json:"fieldSetup"`
	UpdatedAt        time.Time           `json:"updatedAt"`
}
