package httpapi

import (
	"net/http"
	"strconv"

	catalogapp "github.com/Romma711/deck-builder/internal/app/catalog"
	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
	"github.com/gin-gonic/gin"
)

type catalogHandler struct {
	games   ports.GameRepository
	cards   ports.CardRepository
	catalog *catalogapp.Service
}

// RegisterCatalogRoutes monta el catálogo público de la API v3:
//
//	GET /games                 (juegos activos con sus formatos)
//	GET /games/:code           (un juego con sus formatos)
//	GET /cards                 (catálogo, filtros ?game=&q=&limit=&offset=)
//	GET /cards/:id             (una carta del catálogo)
//
// Y, para el editor (con sesión), la búsqueda agrupada por carta:
//
//	GET  /cards/lookup?game=&q=      (cartas con todas sus impresiones)
//	GET  /cards/prints?game=&name=   (impresiones de una carta)
//	POST /cards/import               (importa una impresión del respaldo en vivo)
func RegisterCatalogRoutes(rg *gin.RouterGroup, games ports.GameRepository, cards ports.CardRepository,
	catalog *catalogapp.Service, tokens ports.TokenService) {
	h := &catalogHandler{games: games, cards: cards, catalog: catalog}

	rg.GET("/games", h.listGames)
	rg.GET("/games/:code", h.getGame)
	rg.GET("/cards", h.listCards)
	// Con sesión: solo los usa el editor, y el respaldo en vivo consulta a
	// proveedores externos (no se expone a anónimos).
	rg.GET("/cards/lookup", Auth(tokens), h.lookup)
	rg.GET("/cards/prints", Auth(tokens), h.prints)
	rg.POST("/cards/import", Auth(tokens), h.importCard)
	rg.GET("/cards/:id", h.getCard)
}

// --- games ---

type formatResponse struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	DeckSize       int    `json:"deck_size"`
	MinSize        int    `json:"min_size"`
	MaxSize        int    `json:"max_size"`
	RequiresLeader bool   `json:"requires_leader"`
}

type gameResponse struct {
	Code    string           `json:"code"`
	Name    string           `json:"name"`
	Formats []formatResponse `json:"formats"`
}

func newGameResponse(game *domain.Game) gameResponse {
	formats := make([]formatResponse, 0, len(game.Formats))
	for _, f := range game.Formats {
		formats = append(formats, formatResponse{
			Code:           f.Code,
			Name:           f.Name,
			DeckSize:       f.DeckSize,
			MinSize:        f.MinSize,
			MaxSize:        f.MaxSize,
			RequiresLeader: f.RequiresLeader,
		})
	}
	return gameResponse{Code: game.Code, Name: game.Name, Formats: formats}
}

func (h *catalogHandler) listGames(c *gin.Context) {
	games, err := h.games.FindActive(c.Request.Context())
	if err != nil {
		RespondError(c, err)
		return
	}

	items := make([]gameResponse, 0, len(games))
	for i := range games {
		items = append(items, newGameResponse(&games[i]))
	}
	c.JSON(http.StatusOK, gin.H{"data": items, "meta": gin.H{"total": len(items)}})
}

func (h *catalogHandler) getGame(c *gin.Context) {
	game, err := h.games.FindByCode(c.Request.Context(), c.Param("code"))
	if err != nil {
		RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, newGameResponse(game))
}

// --- cards ---

type cardCatalogResponse struct {
	// Vacío en resultados del respaldo en vivo (aún no están en el catálogo).
	ID         string         `json:"id,omitempty"`
	Game       string         `json:"game"`
	Name       string         `json:"name"`
	SerialSet  string         `json:"serial_set"`
	Variant    string         `json:"variant,omitempty"`
	Image      string         `json:"image"`
	Attributes map[string]any `json:"attributes"`
	ExternalID string         `json:"external_id,omitempty"`
}

func newCardCatalogResponse(card *domain.Card, game string) cardCatalogResponse {
	return cardCatalogResponse{
		ID: card.ID, Game: game, Name: card.Name, SerialSet: card.SerialSet, Variant: card.Variant,
		Image: card.Image, Attributes: card.Attributes, ExternalID: card.ExternalID,
	}
}

func (h *catalogHandler) listCards(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	offset, _ := strconv.Atoi(c.Query("offset"))
	if offset < 0 {
		offset = 0
	}

	cards, total, err := h.cards.Find(c.Request.Context(), ports.CardFilter{
		GameCode: c.Query("game"),
		Query:    c.Query("q"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		RespondError(c, err)
		return
	}

	// Mapa game_id → code para responder con el código, no el UUID.
	gameCodes := map[string]string{}
	if len(cards) > 0 {
		games, err := h.games.FindActive(c.Request.Context())
		if err != nil {
			RespondError(c, err)
			return
		}
		for _, g := range games {
			gameCodes[g.ID] = g.Code
		}
	}

	items := make([]cardCatalogResponse, 0, len(cards))
	for i := range cards {
		items = append(items, cardCatalogResponse{
			ID:         cards[i].ID,
			Game:       gameCodes[cards[i].GameID],
			Name:       cards[i].Name,
			SerialSet:  cards[i].SerialSet,
			Image:      cards[i].Image,
			Attributes: cards[i].Attributes,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"data": items,
		"meta": gin.H{"total": total, "limit": limit, "offset": offset},
	})
}

func (h *catalogHandler) getCard(c *gin.Context) {
	card, err := h.cards.FindByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		RespondError(c, err)
		return
	}

	gameCode := ""
	if games, err := h.games.FindActive(c.Request.Context()); err == nil {
		for _, g := range games {
			if g.ID == card.GameID {
				gameCode = g.Code
				break
			}
		}
	}

	c.JSON(http.StatusOK, cardCatalogResponse{
		ID:         card.ID,
		Game:       gameCode,
		Name:       card.Name,
		SerialSet:  card.SerialSet,
		Image:      card.Image,
		Attributes: card.Attributes,
	})
}

// --- búsqueda agrupada (Fase 7) ---

type cardGroupResponse struct {
	Name   string                `json:"name"`
	Prints []cardCatalogResponse `json:"prints"`
}

func (h *catalogHandler) lookup(c *gin.Context) {
	game := c.Query("game")
	res, err := h.catalog.Lookup(c.Request.Context(), game, c.Query("q"))
	if err != nil {
		RespondError(c, err)
		return
	}
	groups := make([]cardGroupResponse, 0, len(res.Groups))
	for _, g := range res.Groups {
		prints := make([]cardCatalogResponse, 0, len(g.Prints))
		for i := range g.Prints {
			prints = append(prints, newCardCatalogResponse(&g.Prints[i], game))
		}
		groups = append(groups, cardGroupResponse{Name: g.Name, Prints: prints})
	}
	c.JSON(http.StatusOK, gin.H{
		"data": groups,
		"meta": gin.H{"total": len(groups), "source": res.Source, "external_error": res.ExternalError},
	})
}

func (h *catalogHandler) prints(c *gin.Context) {
	game := c.Query("game")
	cards, err := h.catalog.Prints(c.Request.Context(), game, c.Query("name"))
	if err != nil {
		RespondError(c, err)
		return
	}
	items := make([]cardCatalogResponse, 0, len(cards))
	for i := range cards {
		items = append(items, newCardCatalogResponse(&cards[i], game))
	}
	c.JSON(http.StatusOK, gin.H{"data": items, "meta": gin.H{"total": len(items)}})
}

type importRequest struct {
	Game       string `json:"game" validate:"required"`
	ExternalID string `json:"external_id" validate:"required,max=100"`
}

func (h *catalogHandler) importCard(c *gin.Context) {
	var req importRequest
	if !bind(c, &req) {
		return
	}
	card, err := h.catalog.Import(c.Request.Context(), req.Game, req.ExternalID)
	if err != nil {
		RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, newCardCatalogResponse(card, req.Game))
}
