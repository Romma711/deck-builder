// Package tcgdex implementa ports.CardProvider para Pokémon con la API de
// TCGdex (https://tcgdex.dev), gratuita y sin clave.
//
//   - Sincronización: una sola consulta GraphQL sin paginar trae todas las
//     cartas en inglés (~24.000, ~9 MB, un par de segundos). El paginado de
//     su GraphQL falla (noviembre de 2026), así que no se usa.
//   - La fecha de salida y la serie (para excluir TCG Pocket) vienen de la
//     lista de sets: en la consulta de cartas `set.releaseDate` llega vacío y
//     `set.serie` falla.
//   - Respaldo en vivo: la misma consulta con filtro por nombre (subcadena).
package tcgdex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

const (
	DefaultBaseURL   = "https://api.tcgdex.net/v2"
	DefaultUserAgent = "DeckBuilder/0.1"
	minInterval      = 100 * time.Millisecond
	setsTTL          = 6 * time.Hour
	// Tope de impresiones del respaldo en vivo (una búsqueda corta como "pi"
	// trae miles).
	maxSearchResults = 300
)

const cardFields = `id localId name category hp types stage evolveFrom suffix
	energyType trainerType regulationMark rarity image effect
	legal { standard expanded } set { id }`

// Provider es el proveedor de cartas de Pokémon.
type Provider struct {
	baseURL   string
	userAgent string
	http      *http.Client

	mu   sync.Mutex
	last time.Time

	setsMu     sync.Mutex
	sets       map[string]setInfo
	setsLoaded time.Time
}

var _ ports.CardProvider = (*Provider)(nil)

// New crea el proveedor. baseURL y userAgent vacíos usan los de TCGdex.
func New(baseURL, userAgent string) *Provider {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	return &Provider{
		baseURL: strings.TrimRight(baseURL, "/"), userAgent: userAgent,
		http: &http.Client{Timeout: 2 * time.Minute},
	}
}

func (p *Provider) Name() string     { return "tcgdex" }
func (p *Provider) GameCode() string { return "pokemon" }

// Each recorre el catálogo completo. Las reglas que dependen de otras
// impresiones (legalidad y ACE SPEC por nombre) se calculan sobre el total.
func (p *Provider) Each(ctx context.Context, fn func(*domain.Card, error) error) error {
	sets, err := p.loadSets(ctx, true)
	if err != nil {
		return err
	}
	var data struct {
		Cards []card `json:"cards"`
	}
	if err := p.query(ctx, "{ cards { "+cardFields+" } }", nil, &data); err != nil {
		return err
	}
	groups := aggregate(data.Cards, sets)
	for i := range data.Cards {
		mapped, mapErr := toDomain(&data.Cards[i], sets, groups)
		if err := fn(mapped, mapErr); err != nil {
			return err
		}
	}
	return nil
}

// Search busca por nombre (subcadena, sin distinguir mayúsculas).
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]domain.Card, error) {
	sets, err := p.loadSets(ctx, false)
	if err != nil {
		return nil, err
	}
	var data struct {
		Cards []card `json:"cards"`
	}
	q := "query($name: String) { cards(filters: {name: $name}) { " + cardFields + " } }"
	if err := p.query(ctx, q, map[string]any{"name": query}, &data); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxSearchResults {
		limit = maxSearchResults
	}
	groups := aggregate(data.Cards, sets)
	out := make([]domain.Card, 0)
	for i := range data.Cards {
		mapped, err := toDomain(&data.Cards[i], sets, groups)
		if err != nil {
			continue // excluidas (TCG Pocket) o sin datos para mapear
		}
		out = append(out, *mapped)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Fetch trae una impresión por su id de TCGdex ("xy3-72").
func (p *Provider) Fetch(ctx context.Context, externalID string) (*domain.Card, error) {
	sets, err := p.loadSets(ctx, false)
	if err != nil {
		return nil, err
	}
	var data struct {
		Card *card `json:"card"`
	}
	q := "query($id: ID!) { card(id: $id) { " + cardFields + " } }"
	if err := p.query(ctx, q, map[string]any{"id": externalID}, &data); err != nil {
		return nil, err
	}
	if data.Card == nil {
		return nil, fmt.Errorf("%w: carta %q en tcgdex", domain.ErrNotFound, externalID)
	}
	mapped, err := toDomain(data.Card, sets, aggregate([]card{*data.Card}, sets))
	if errors.Is(err, ports.ErrSkipCard) {
		return nil, fmt.Errorf("%w: carta %q excluida", domain.ErrNotFound, externalID)
	}
	return mapped, err
}

// loadSets trae los sets (nombre, serie y fecha). La sincronización siempre
// los refresca; el respaldo en vivo usa la copia si tiene menos de 6 horas.
func (p *Provider) loadSets(ctx context.Context, fresh bool) (map[string]setInfo, error) {
	p.setsMu.Lock()
	defer p.setsMu.Unlock()
	if !fresh && p.sets != nil && time.Since(p.setsLoaded) < setsTTL {
		return p.sets, nil
	}
	var data struct {
		Sets []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			ReleaseDate string `json:"releaseDate"`
			Serie       struct {
				ID string `json:"id"`
			} `json:"serie"`
		} `json:"sets"`
	}
	if err := p.query(ctx, "{ sets { id name releaseDate serie { id } } }", nil, &data); err != nil {
		return nil, err
	}
	sets := make(map[string]setInfo, len(data.Sets))
	for _, s := range data.Sets {
		sets[s.ID] = setInfo{Name: s.Name, Serie: s.Serie.ID, ReleaseDate: s.ReleaseDate}
	}
	p.sets, p.setsLoaded = sets, time.Now()
	return sets, nil
}

// query ejecuta una consulta GraphQL y decodifica "data" en out.
func (p *Provider) query(ctx context.Context, query string, variables map[string]any, out any) error {
	if err := p.throttle(ctx); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/graphql", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent)

	resp, err := p.http.Do(req)
	if err != nil {
		return fmt.Errorf("tcgdex: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tcgdex: respuesta %d", resp.StatusCode)
	}

	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return fmt.Errorf("tcgdex: respuesta inválida: %w", err)
	}
	if len(envelope.Errors) > 0 {
		return fmt.Errorf("tcgdex: %s", envelope.Errors[0].Message)
	}
	return json.Unmarshal(envelope.Data, out)
}

// throttle espacia las peticiones: TCGdex no publica un límite, pero el
// respaldo en vivo no tiene por qué ir más rápido que con Scryfall.
func (p *Provider) throttle(ctx context.Context) error {
	p.mu.Lock()
	wait := time.Until(p.last.Add(minInterval))
	p.last = time.Now().Add(max(wait, 0))
	p.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	select {
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
