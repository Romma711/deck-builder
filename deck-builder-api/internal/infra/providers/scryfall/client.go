// Package scryfall implementa ports.CardProvider para Magic con la API de
// Scryfall (https://scryfall.com/docs/api).
//
//   - Sincronización: descarga masiva "default_cards" (JSONL comprimido, una
//     carta por línea, se actualiza a diario). Se lee en streaming: el archivo
//     completo pesa cientos de MB.
//   - Respaldo en vivo: /cards/search y /cards/{id}, con un mínimo de 100 ms
//     entre peticiones como pide Scryfall.
package scryfall

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

const (
	DefaultBaseURL = "https://api.scryfall.com"
	// Scryfall exige User-Agent y Accept. Identifica la app, no a personas.
	DefaultUserAgent = "DeckBuilder/0.1"
	minInterval      = 100 * time.Millisecond
)

// Provider es el proveedor de cartas de Magic.
type Provider struct {
	baseURL   string
	userAgent string
	http      *http.Client

	mu   sync.Mutex
	last time.Time
}

var _ ports.CardProvider = (*Provider)(nil)

// New crea el proveedor. baseURL y userAgent vacíos usan los de Scryfall.
func New(baseURL, userAgent string) *Provider {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	return &Provider{
		baseURL: strings.TrimRight(baseURL, "/"), userAgent: userAgent,
		// Sin timeout global: la descarga masiva tarda minutos. Cada petición
		// en vivo usa el contexto del request.
		http: &http.Client{},
	}
}

func (p *Provider) Name() string     { return "scryfall" }
func (p *Provider) GameCode() string { return "mtg" }

// throttle espacia las peticiones (Scryfall: 50–100 ms entre peticiones).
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

func (p *Provider) get(ctx context.Context, rawURL string) (*http.Response, error) {
	if err := p.throttle(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", p.userAgent)
	req.Header.Set("Accept", "application/json")
	return p.http.Do(req)
}

func (p *Provider) getJSON(ctx context.Context, rawURL string, dst any) error {
	resp, err := p.get(ctx, rawURL)
	if err != nil {
		return fmt.Errorf("scryfall: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return domain.ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("scryfall: HTTP %d en %s", resp.StatusCode, rawURL)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// Each recorre la descarga masiva "default_cards".
func (p *Provider) Each(ctx context.Context, fn func(*domain.Card, error) error) error {
	var meta struct {
		DownloadURI string `json:"jsonl_download_uri"`
	}
	if err := p.getJSON(ctx, p.baseURL+"/bulk-data/default-cards", &meta); err != nil {
		return fmt.Errorf("metadatos de la descarga masiva: %w", err)
	}
	if meta.DownloadURI == "" {
		return errors.New("scryfall: la descarga masiva no informa jsonl_download_uri")
	}

	resp, err := p.get(ctx, meta.DownloadURI)
	if err != nil {
		return fmt.Errorf("descargar default_cards: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("descargar default_cards: HTTP %d", resp.StatusCode)
	}

	var body io.Reader = resp.Body
	if strings.HasSuffix(meta.DownloadURI, ".gz") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return fmt.Errorf("descomprimir default_cards: %w", err)
		}
		defer gz.Close()
		body = gz
	}

	reader := bufio.NewReaderSize(body, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var c card
			if jerr := json.Unmarshal(line, &c); jerr != nil {
				return fmt.Errorf("línea inválida en default_cards: %w", jerr)
			}
			mapped, merr := toDomain(&c)
			if merr != nil {
				mapped = &domain.Card{Name: c.Name, ExternalID: c.ID}
			}
			if ferr := fn(mapped, merr); ferr != nil {
				return ferr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("leer default_cards: %w", err)
		}
	}
}

// Search busca en vivo todas las impresiones de las cartas que coinciden.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]domain.Card, error) {
	q := url.Values{}
	q.Set("q", strings.TrimSpace(query)+" game:paper")
	q.Set("unique", "prints")
	q.Set("order", "released")
	var page struct {
		Data []card `json:"data"`
	}
	err := p.getJSON(ctx, p.baseURL+"/cards/search?"+q.Encode(), &page)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil // Scryfall responde 404 cuando no hay resultados
	}
	if err != nil {
		return nil, err
	}
	out := make([]domain.Card, 0, len(page.Data))
	for i := range page.Data {
		if mapped, err := toDomain(&page.Data[i]); err == nil {
			out = append(out, *mapped)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// Fetch trae una impresión por su id de Scryfall.
func (p *Provider) Fetch(ctx context.Context, externalID string) (*domain.Card, error) {
	var c card
	if err := p.getJSON(ctx, p.baseURL+"/cards/"+url.PathEscape(externalID), &c); err != nil {
		return nil, err
	}
	mapped, err := toDomain(&c)
	if errors.Is(err, ports.ErrSkipCard) {
		return nil, domain.ErrNotFound // no se juega en papel: no se importa
	}
	return mapped, err
}
