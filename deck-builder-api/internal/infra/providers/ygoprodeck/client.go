// Package ygoprodeck implementa ports.CardProvider para Yu-Gi-Oh! con la API
// v7 de YGOPRODeck (https://ygoprodeck.com/api-guide/), sin clave.
//
// Condiciones de uso (verificadas en noviembre de 2026):
//   - Guardar los datos localmente: la sincronización baja todo en una sola
//     petición (cardinfo.php, ~25 MB) y el respaldo en vivo solo se usa
//     cuando el catálogo propio no tiene la carta.
//   - Límite de 20 peticiones por segundo (si se supera, bloqueo de 1 hora):
//     acá se espacian 100 ms (10 por segundo como máximo).
//   - Prohíbe enlazar sus imágenes: las cartas apuntan a nuestro /media, que
//     baja y guarda cada imagen la primera vez (ver internal/infra/media).
package ygoprodeck

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

const (
	DefaultBaseURL   = "https://db.ygoprodeck.com/api/v7"
	DefaultUserAgent = "DeckBuilder/0.1"
	minInterval      = 100 * time.Millisecond
	maxSearchResults = 300
)

// Provider es el proveedor de cartas de Yu-Gi-Oh!.
type Provider struct {
	baseURL   string
	userAgent string
	mediaURL  string // base pública de las imágenes propias ("https://…/media")
	http      *http.Client

	mu   sync.Mutex
	last time.Time
}

var _ ports.CardProvider = (*Provider)(nil)

// New crea el proveedor. mediaURL es la URL pública de /media de esta API
// (las imágenes se sirven desde acá, nunca desde YGOPRODeck).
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
		http:     &http.Client{Timeout: 3 * time.Minute},
	}
}

func (p *Provider) Name() string     { return "ygoprodeck" }
func (p *Provider) GameCode() string { return "yugioh" }

// Each baja el catálogo completo y emite una carta por impresión.
func (p *Provider) Each(ctx context.Context, fn func(*domain.Card, error) error) error {
	cards, err := p.cardinfo(ctx, url.Values{"misc": {"yes"}})
	if err != nil {
		return err
	}
	for i := range cards {
		prints, mapErr := p.toDomain(&cards[i])
		if mapErr != nil {
			if err := fn(nil, mapErr); err != nil {
				return err
			}
			continue
		}
		for _, print := range prints {
			if err := fn(print, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// Search busca por parte del nombre (respaldo en vivo).
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]domain.Card, error) {
	cards, err := p.cardinfo(ctx, url.Values{"fname": {query}, "misc": {"yes"}})
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxSearchResults {
		limit = maxSearchResults
	}
	out := make([]domain.Card, 0)
	for i := range cards {
		prints, err := p.toDomain(&cards[i])
		if err != nil {
			continue
		}
		for _, print := range prints {
			out = append(out, *print)
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

// Fetch trae una impresión por su id externo ("<passcode>|<set_code>|<rareza>").
func (p *Provider) Fetch(ctx context.Context, externalID string) (*domain.Card, error) {
	passcode, _, _ := strings.Cut(externalID, "|")
	cards, err := p.cardinfo(ctx, url.Values{"id": {passcode}, "misc": {"yes"}})
	if err != nil {
		return nil, err
	}
	for i := range cards {
		prints, err := p.toDomain(&cards[i])
		if err != nil {
			continue
		}
		for _, print := range prints {
			if print.ExternalID == externalID {
				return print, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: impresión %q en ygoprodeck", domain.ErrNotFound, externalID)
}

func (p *Provider) cardinfo(ctx context.Context, params url.Values) ([]card, error) {
	if err := p.throttle(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/cardinfo.php?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ygoprodeck: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusBadRequest:
		return nil, nil // "No card matching your query was found"
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("ygoprodeck: respuesta %d", resp.StatusCode)
	}
	var body struct {
		Data []card `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("ygoprodeck: respuesta inválida: %w", err)
	}
	return body.Data, nil
}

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
