// Comando de sincronización del catálogo de cartas (Fase 7).
//
// Recorre el catálogo completo del proveedor de cada juego y lo vuelca al
// catálogo propio. Pensado para correr a mano o con cron (no es un servidor):
//
//	sync                # todos los juegos con proveedor
//	sync -game mtg      # un juego
//
// Requiere DATABASE_URL y que la API ya haya aplicado las migraciones.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Romma711/deck-builder/internal/app/catalog"
	"github.com/Romma711/deck-builder/internal/app/gamespec"
	"github.com/Romma711/deck-builder/internal/infra/postgres"
	"github.com/Romma711/deck-builder/internal/infra/providers/optcg"
	"github.com/Romma711/deck-builder/internal/infra/providers/scryfall"
	"github.com/Romma711/deck-builder/internal/infra/providers/tcgdex"
	"github.com/Romma711/deck-builder/internal/infra/providers/ygoprodeck"
	"github.com/Romma711/deck-builder/internal/ports"
	"github.com/joho/godotenv"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	game := flag.String("game", "", "código del juego a sincronizar (vacío = todos)")
	flag.Parse()

	_ = godotenv.Load()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("falta DATABASE_URL")
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// Sin log de SQL: los lotes son enormes.
	db, err := postgres.Open(dbCtx, postgres.Options{DSN: dsn, MaxOpenConns: 4, MaxIdleConns: 2, ConnMaxLife: 30 * time.Minute})
	if err != nil {
		return fmt.Errorf("base de datos: %w", err)
	}

	specs, err := gamespec.NewRegistry(gamespec.MTGSpec{}, gamespec.PokemonSpec{}, gamespec.YuGiOhSpec{}, gamespec.OnePieceSpec{})
	if err != nil {
		return err
	}
	providers := []ports.CardProvider{
		scryfall.New(os.Getenv("SCRYFALL_BASE_URL"), os.Getenv("SCRYFALL_USER_AGENT")),
		tcgdex.New(os.Getenv("TCGDEX_BASE_URL"), os.Getenv("TCGDEX_USER_AGENT")),
		optcg.New(os.Getenv("OPTCG_BASE_URL"), os.Getenv("OPTCG_USER_AGENT"), mediaBaseURL()),
		ygoprodeck.New(os.Getenv("YGOPRODECK_BASE_URL"), os.Getenv("YGOPRODECK_USER_AGENT"), mediaBaseURL()),
	}
	svc := catalog.NewService(
		postgres.NewGameRepository(db), postgres.NewCardRepository(db),
		postgres.NewCatalogSyncRepository(db), specs, logger, providers...,
	)

	games := []string{*game}
	if *game == "" {
		games = games[:0]
		for _, p := range providers {
			games = append(games, p.GameCode())
		}
	}
	for _, code := range games {
		started := time.Now()
		logger.Info("sincronización iniciada", "game", code)
		r, err := svc.Sync(ctx, code)
		if err != nil {
			return fmt.Errorf("sincronizar %s: %w", code, err)
		}
		logger.Info("sincronización terminada", "game", code, "leídas", r.Seen, "excluidas", r.Skipped,
			"cambios", r.Changed, "borradas", r.Removed, "conservadas_en_uso", r.KeptInUse,
			"cuarentena", r.Quarantined, "duración", time.Since(started).Round(time.Second))
	}
	return nil
}

// mediaBaseURL es la URL pública de /media de la API: las cartas de Yu-Gi-Oh!
// guardan su imagen con esta base (YGOPRODeck no deja enlazar las suyas).
func mediaBaseURL() string {
	if v := os.Getenv("MEDIA_BASE_URL"); v != "" {
		return v
	}
	return "http://localhost:8080/media"
}
