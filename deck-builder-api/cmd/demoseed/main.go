// Comando demoseed: crea los mazos de ejemplo públicos de la demo (uno o dos
// por juego) a nombre del usuario "ejemplos".
//
// Usa la API HTTP, así los mazos pasan por las mismas validaciones que los de
// cualquier usuario. Las cartas se resuelven por nombre (y por número en One
// Piece) contra el catálogo ya sincronizado: hay que correr `sync` antes.
//
// La contraseña del usuario se genera al azar y no se guarda: nadie puede
// entrar a esa cuenta. Si el usuario ya existe, no hace nada (se puede correr
// de nuevo sin duplicar). Para regenerar los ejemplos, borrá ese usuario.
//
//	docker compose -f docker-compose.prod.yml run --rm --entrypoint demoseed api
package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

//go:embed decks.json
var decksJSON []byte

type cardRef struct {
	Name     string `json:"name"`
	Number   string `json:"number,omitempty"` // número de carta (One Piece)
	Quantity int    `json:"quantity,omitempty"`
	Zone     string `json:"zone,omitempty"`
}

type deckDef struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Game        string    `json:"game"`
	Format      string    `json:"format"`
	Leader      *cardRef  `json:"leader,omitempty"`
	Cards       []cardRef `json:"cards"`
}

type print struct {
	Name       string         `json:"name"`
	SerialSet  string         `json:"serial_set"`
	Variant    string         `json:"variant"`
	Image      string         `json:"image"`
	Attributes map[string]any `json:"attributes"`
}

type client struct {
	base  string
	token string
	http  *http.Client
	last  time.Time
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	api := env("API_URL", "http://localhost:8080")
	username := env("DEMO_USERNAME", "ejemplos")
	email := env("DEMO_EMAIL", username+"@example.invalid")
	site := strings.TrimRight(os.Getenv("SITE_URL"), "/")

	var decks []deckDef
	if err := json.Unmarshal(decksJSON, &decks); err != nil {
		return fmt.Errorf("decks.json: %w", err)
	}

	c := &client{base: strings.TrimRight(api, "/") + "/api/v3", http: &http.Client{Timeout: 30 * time.Second}}
	password := randomPassword()
	status, body, err := c.do(http.MethodPost, "/auth/register", map[string]string{"username": username, "email": email, "password": password})
	if err != nil {
		return err
	}
	if status == http.StatusConflict {
		fmt.Printf("El usuario %q ya existe: los ejemplos ya están sembrados.\n", username)
		fmt.Println("Para regenerarlos, borrá ese usuario (y sus mazos) y volvé a correr este comando.")
		return nil
	}
	if status != http.StatusCreated {
		return fmt.Errorf("registro: %d %s", status, body)
	}
	status, body, err = c.do(http.MethodPost, "/auth/login", map[string]string{"username": username, "password": password})
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("login: %d %s %v", status, body, err)
	}
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(unwrap(body), &tokens); err != nil || tokens.AccessToken == "" {
		return fmt.Errorf("login: respuesta inesperada %s", body)
	}
	c.token = tokens.AccessToken

	failed := 0
	for _, d := range decks {
		id, err := c.createDeck(d)
		if err != nil {
			failed++
			fmt.Printf("✗ %s (%s/%s): %v\n", d.Name, d.Game, d.Format, err)
			continue
		}
		fmt.Printf("✓ %s (%s/%s) %s/decks/%s\n", d.Name, d.Game, d.Format, site, id)
	}
	if failed > 0 {
		return fmt.Errorf("%d de %d mazos no se pudieron crear", failed, len(decks))
	}
	return nil
}

// createDeck resuelve las cartas en el catálogo y crea el mazo.
func (c *client) createDeck(d deckDef) (string, error) {
	type cardInput struct {
		Name       string         `json:"name"`
		SerialSet  string         `json:"serial_set"`
		Variant    string         `json:"variant,omitempty"`
		Image      string         `json:"image,omitempty"`
		Attributes map[string]any `json:"attributes"`
	}
	type entry struct {
		Card     cardInput `json:"card"`
		Quantity int       `json:"quantity"`
		Zone     string    `json:"zone,omitempty"`
	}
	toInput := func(p print) cardInput {
		return cardInput{Name: p.Name, SerialSet: p.SerialSet, Variant: p.Variant, Image: p.Image, Attributes: p.Attributes}
	}

	var missing []string
	resolve := func(ref cardRef) (print, bool) {
		p, err := c.pick(d.Game, d.Format, ref)
		if err != nil {
			missing = append(missing, fmt.Sprintf("%s (%v)", ref.Name, err))
			return print{}, false
		}
		return p, true
	}

	body := map[string]any{
		"name": d.Name, "description": d.Description, "game": d.Game, "format": d.Format, "private": false,
	}
	size := 0
	if d.Leader != nil {
		if p, ok := resolve(*d.Leader); ok {
			body["leader"] = toInput(p)
			// En Magic el comandante es parte de las 100 cartas.
			if d.Game == "mtg" {
				size++
			}
		}
	}
	entries := []entry{}
	for _, ref := range d.Cards {
		p, ok := resolve(ref)
		if !ok {
			continue
		}
		entries = append(entries, entry{Card: toInput(p), Quantity: ref.Quantity, Zone: ref.Zone})
		if ref.Zone == "" || ref.Zone == "main" {
			size += ref.Quantity
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("cartas no encontradas en el catálogo: %s", strings.Join(missing, "; "))
	}
	body["cards"] = entries
	body["deck_size"] = size

	status, resp, err := c.do(http.MethodPost, "/decks", body)
	if err != nil {
		return "", err
	}
	if status != http.StatusCreated {
		return "", fmt.Errorf("la API lo rechazó (%d): %s", status, resp)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(unwrap(resp), &created)
	return created.ID, nil
}

// pick elige la impresión: por número de carta si viene (One Piece), si no
// una legal en el formato cuando el juego lo informa (Pokémon), y si no la
// más reciente (el catálogo las devuelve ordenadas así).
func (c *client) pick(game, format string, ref cardRef) (print, error) {
	q := url.Values{"game": {game}, "name": {ref.Name}}
	status, body, err := c.do(http.MethodGet, "/cards/prints?"+q.Encode(), nil)
	if err != nil {
		return print{}, err
	}
	if status != http.StatusOK {
		return print{}, fmt.Errorf("prints %d", status)
	}
	var prints []print
	if err := json.Unmarshal(unwrap(body), &prints); err != nil {
		return print{}, err
	}
	candidates := prints[:0:0]
	for _, p := range prints {
		if ref.Number != "" && p.SerialSet != ref.Number {
			continue
		}
		if legal, ok := p.Attributes["legal_"+format].(bool); ok && !legal {
			continue
		}
		candidates = append(candidates, p)
	}
	if len(candidates) == 0 {
		return print{}, fmt.Errorf("sin impresión válida para %s/%s", game, format)
	}
	// Preferimos la impresión normal (sin variante) y con imagen.
	best := candidates[0]
	for _, p := range candidates {
		if (best.Variant != "" && p.Variant == "") || (best.Image == "" && p.Image != "" && p.Variant == best.Variant) {
			best = p
		}
	}
	return best, nil
}

// do hace una petición JSON, a no más de ~8 por segundo (rate limit de la API).
func (c *client) do(method, path string, payload any) (int, []byte, error) {
	if wait := time.Until(c.last.Add(120 * time.Millisecond)); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, body, err
}

// unwrap devuelve "data" si la respuesta viene envuelta ({"data": …}).
func unwrap(body []byte) []byte {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &env) == nil && len(env.Data) > 0 {
		return env.Data
	}
	return body
}

func randomPassword() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
