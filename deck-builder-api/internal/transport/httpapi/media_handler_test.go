package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Romma711/deck-builder/internal/domain"
)

type fakeImages struct{ dir string }

func (f fakeImages) Path(_ context.Context, id string) (string, error) {
	if id != "46986420" {
		return "", fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	path := filepath.Join(f.dir, id+".jpg")
	return path, os.WriteFile(path, []byte("jpeg"), 0o644)
}

func TestMediaRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	RegisterMediaRoutes(engine, MediaStores{YuGiOh: fakeImages{dir: t.TempDir()}, OnePiece: fakeImages{dir: t.TempDir()}})

	cases := []struct {
		path string
		code int
	}{
		{"/media/ygo/46986420.jpg", http.StatusOK},
		{"/media/ygo/1.jpg", http.StatusNotFound},
		{"/media/ygo/..%2F..%2Fetc%2Fpasswd", http.StatusNotFound}, // solo dígitos
		{"/media/ygo/abc.jpg", http.StatusNotFound},
		{"/media/op/46986420.jpg", http.StatusOK},
		{"/media/op/..jpg", http.StatusNotFound},
		{"/media/op/a..b.jpg", http.StatusNotFound},
		{"/media/op/.hidden.jpg", http.StatusNotFound},
		{"/media/op/OP01-001%2F..%2Fx.jpg", http.StatusNotFound},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.code {
			t.Errorf("%s: código %d, esperaba %d", tc.path, w.Code, tc.code)
		}
		if tc.code == http.StatusOK && w.Header().Get("Cache-Control") == "" {
			t.Errorf("%s: falta Cache-Control", tc.path)
		}
	}
}
