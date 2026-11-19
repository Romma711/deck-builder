package ports

import (
	"context"
	"time"
)

// SyncRun es el registro de una corrida de sincronización.
type SyncRun struct {
	ID          string
	GameID      string
	Provider    string
	Status      string // running | ok | failed
	Seen        int
	Skipped     int
	Changed     int
	Quarantined int
	Removed     int // ya no las manda el proveedor: borradas
	KeptInUse   int // ya no las manda, pero las usa un mazo: conservadas
	Error       string
	StartedAt   time.Time
	FinishedAt  *time.Time
}

// QuarantinedCard es una carta del proveedor que el GameSpec rechazó.
type QuarantinedCard struct {
	ExternalID string
	Name       string
	Reason     string
}

// CatalogSyncRepository persiste corridas y cuarentena.
type CatalogSyncRepository interface {
	StartRun(ctx context.Context, run *SyncRun) error
	FinishRun(ctx context.Context, run *SyncRun) error
	// ReplaceQuarantine reemplaza la cuarentena del proveedor por la de la
	// última corrida (las cartas corregidas dejan de figurar).
	ReplaceQuarantine(ctx context.Context, gameID, provider string, cards []QuarantinedCard, at time.Time) error
}
