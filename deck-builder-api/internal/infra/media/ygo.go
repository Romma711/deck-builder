// Package media guarda y sirve imágenes de cartas que el proveedor no deja
// enlazar. YGOPRODeck prohíbe el hotlink ("download and re-host the images
// yourself", bajo amenaza de bloquear la IP): cada imagen se baja una sola vez,
// la primera vez que alguien la pide, y queda en disco.
package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

const (
	// DefaultYGOUpstream es la imagen chica (~25 KB, 168×246): alcanza para
	// las miniaturas y el detalle del front.
	DefaultYGOUpstream = "https://images.ygoprodeck.com/images/cards_small/%s.jpg"
	// Espaciado entre descargas: YGOPRODeck limita a 20 peticiones/seg (y
	// bloquea 1 hora si se supera); acá, 10 como máximo.
	minInterval = 100 * time.Millisecond
)

var _ ports.CardImageStore = (*YGOImages)(nil)

// YGOImages es el caché de imágenes de Yu-Gi-Oh! en disco.
type YGOImages struct {
	dir       string
	upstream  string // formato con %s = passcode
	userAgent string
	http      *http.Client

	mu       sync.Mutex
	last     time.Time
	inflight map[string]*download
}

type download struct {
	done chan struct{}
	err  error
}

// NewYGOImages crea el caché en dir/ygo. upstream vacío usa YGOPRODeck.
func NewYGOImages(dir, upstream, userAgent string) (*YGOImages, error) {
	if upstream == "" {
		upstream = DefaultYGOUpstream
	}
	if userAgent == "" {
		userAgent = "DeckBuilder/0.1"
	}
	full := filepath.Join(dir, "ygo")
	if err := os.MkdirAll(full, 0o755); err != nil {
		return nil, fmt.Errorf("media: crear %s: %w", full, err)
	}
	return &YGOImages{
		dir: full, upstream: upstream, userAgent: userAgent,
		http:     &http.Client{Timeout: 30 * time.Second},
		inflight: map[string]*download{},
	}, nil
}

// Path devuelve el archivo local de la imagen (passcode numérico ya
// validado), bajándola si todavía no está. Pedidos simultáneos de la misma
// imagen esperan a una sola descarga.
func (s *YGOImages) Path(ctx context.Context, passcode string) (string, error) {
	path := filepath.Join(s.dir, passcode+".jpg")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}

	s.mu.Lock()
	if d, ok := s.inflight[passcode]; ok {
		s.mu.Unlock()
		select {
		case <-d.done:
			return path, d.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	d := &download{done: make(chan struct{})}
	s.inflight[passcode] = d
	s.mu.Unlock()

	// La descarga no depende del pedido que la disparó: si ese cliente se va,
	// la imagen igual queda guardada para el próximo.
	d.err = s.fetch(context.WithoutCancel(ctx), passcode, path)
	close(d.done)
	s.mu.Lock()
	delete(s.inflight, passcode)
	s.mu.Unlock()
	return path, d.err
}

func (s *YGOImages) fetch(ctx context.Context, passcode, path string) error {
	if err := s.throttle(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(s.upstream, passcode), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", s.userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("media: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: imagen %s", domain.ErrNotFound, passcode)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("media: respuesta %d del proveedor", resp.StatusCode)
	}

	// Se escribe en un temporal y se renombra: nunca queda un archivo a medias.
	tmp, err := os.CreateTemp(s.dir, passcode+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, io.LimitReader(resp.Body, 5<<20)); err != nil {
		tmp.Close()
		return fmt.Errorf("media: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// CreateTemp crea con 0600: legible por otros (un proxy que sirva el volumen).
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *YGOImages) throttle(ctx context.Context) error {
	s.mu.Lock()
	wait := time.Until(s.last.Add(minInterval))
	s.last = time.Now().Add(max(wait, 0))
	s.mu.Unlock()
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
