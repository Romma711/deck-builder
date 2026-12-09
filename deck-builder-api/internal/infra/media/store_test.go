package media

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
)

func fakeUpstream(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/46986420.jpg" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("\xff\xd8jpeg"))
	}))
}

func TestPath_BajaUnaSolaVezAunqueLaPidanJuntos(t *testing.T) {
	var hits atomic.Int32
	srv := fakeUpstream(t, &hits)
	defer srv.Close()
	dir := t.TempDir()
	store, err := NewYGOImages(dir, srv.URL+"/%s.jpg", "")
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.Path(context.Background(), "46986420"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if _, err := store.Path(context.Background(), "46986420"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Errorf("descargas = %d, esperaba 1", hits.Load())
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "ygo", "46986420.jpg"))
	if string(raw) != "\xff\xd8jpeg" {
		t.Errorf("contenido guardado: %q", raw)
	}
	if info, _ := os.Stat(filepath.Join(dir, "ygo", "46986420.jpg")); info.Mode().Perm() != 0o644 {
		t.Errorf("permisos %v, esperaba 0644", info.Mode().Perm())
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, "ygo", "*.tmp"))
	if len(leftovers) != 0 {
		t.Errorf("quedaron temporales: %v", leftovers)
	}
}

func TestPath_ImagenInexistente(t *testing.T) {
	var hits atomic.Int32
	srv := fakeUpstream(t, &hits)
	defer srv.Close()
	store, _ := NewYGOImages(t.TempDir(), srv.URL+"/%s.jpg", "")
	if _, err := store.Path(context.Background(), "1"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("esperaba ErrNotFound, vino %v", err)
	}
}
