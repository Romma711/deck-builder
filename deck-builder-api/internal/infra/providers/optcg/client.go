// Package optcg implementa ports.CardProvider para One Piece Card Game con
// optcgapi.com (gratis, sin clave).
//
//   - Sincronización: tres listados completos (sets de boosters, starter decks
//     y promos), ~5.500 entradas y ~3 MB en total.
//   - optcgapi no busca por nombre: no hay respaldo en vivo (Search devuelve
//     vacío y Fetch, no encontrada). Las cartas nuevas llegan con la
//     sincronización.
package optcg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

const (
	DefaultBaseURL   = "https://optcgapi.com/api"
	DefaultUserAgent = "DeckBuilder/0.1"
)

// Listados completos que se sincronizan (verificados en noviembre de 2026;
// /allPromoCards/ devuelve 404, el de promos es /allPromos/).
var listings = []string{"allSetCards", "allSTCards", "allPromos"}

// Provider es el proveedor de cartas de One Piece.
type Provider struct {
	baseURL   string
	userAgent string
	mediaURL  string // base pública de /media de la API ("" = enlazar optcgapi)
	http      *http.Client
}

var _ ports.CardProvider = (*Provider)(nil)

// New crea el proveedor. baseURL y userAgent vacíos usan los de optcgapi.
// mediaURL es la URL pública de /media de esta API: las imágenes se sirven
// desde ahí (internal/infra/media) en vez de enlazar el servidor de optcgapi.
func New(baseURL, userAgent, mediaURL string) *Provider {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	return &Provider{
		baseURL: strings.TrimRight(baseURL, "/"), userAgent: userAgent,
		mediaURL: strings.TrimRight(mediaURL, "/"),
		http:     &http.Client{Timeout: 2 * time.Minute},
	}
}

func (p *Provider) Name() string     { return "optcgapi" }
func (p *Provider) GameCode() string { return "onepiece" }

// Each trae los tres listados y mapea todas las entradas juntas: el nombre de
// cada carta se decide mirando todas sus impresiones (ver canonicalNames).
func (p *Provider) Each(ctx context.Context, fn func(*domain.Card, error) error) error {
	var all []entry
	for _, listing := range listings {
		var batch []entry
		if err := p.get(ctx, listing, &batch); err != nil {
			return err
		}
		all = append(all, batch...)
	}
	for _, mapped := range mapAll(all, p.mediaURL) {
		if err := fn(mapped.card, mapped.err); err != nil {
			return err
		}
	}
	return nil
}

// Search: optcgapi no busca por nombre.
func (p *Provider) Search(context.Context, string, int) ([]domain.Card, error) {
	return nil, nil
}

// Fetch: sin búsqueda en vivo no hay nada que importar.
func (p *Provider) Fetch(_ context.Context, externalID string) (*domain.Card, error) {
	return nil, fmt.Errorf("%w: optcgapi no permite importar cartas sueltas (%s)", domain.ErrNotFound, externalID)
}

func (p *Provider) get(ctx context.Context, listing string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/"+listing+"/", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return fmt.Errorf("optcgapi %s: %w", listing, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("optcgapi %s: respuesta %d", listing, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("optcgapi %s: respuesta inválida: %w", listing, err)
	}
	return nil
}
