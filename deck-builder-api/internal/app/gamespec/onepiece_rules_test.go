package gamespec

import (
	"testing"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
)

func op(number, cardType string, colors []string, extra map[string]any) domain.Card {
	attrs := map[string]any{"card_type": cardType, "colors": colors}
	if cardType == "Leader" {
		attrs["life"] = 5.0
	}
	for k, v := range extra {
		attrs[k] = v
	}
	return domain.Card{Name: "Carta " + number, SerialSet: number, Image: "https://x.dev/op.png", Attributes: attrs}
}

var (
	zoroLeader = op("OP01-001", "Leader", []string{"Red"}, nil)
	luffyGR    = op("OP13-001", "Leader", []string{"Green", "Red"}, nil)
	rayleigh   = op("OP12-001", "Leader", []string{"Red"}, map[string]any{"text": "Under the rules of this game, you cannot include cards with a cost of 5 or more in your deck."})
	imu        = op("OP13-079", "Leader", []string{"Black"}, map[string]any{"text": "Under the rules of this game, you cannot include Events with a cost of 2 or more in your deck and at the start of the game, play up to 1 [Mary Geoise] type Stage card from your deck."})
	namiEB     = op("P-117", "Leader", []string{"Blue"}, map[string]any{"text": `Under the rules of this game, you can only include "East Blue" type cards in your deck and when your deck is reduced to 0, you win the game instead of losing.`})
	redChar    = op("OP01-004", "Character", []string{"Red"}, map[string]any{"cost": 3.0})
	redBig     = op("OP01-016", "Character", []string{"Red"}, map[string]any{"cost": 5.0})
	greenChar  = op("OP01-025", "Character", []string{"Green"}, map[string]any{"cost": 2.0})
	blackEvent = op("OP13-090", "Event", []string{"Black"}, map[string]any{"cost": 2.0})
	blackCheap = op("OP13-091", "Event", []string{"Black"}, map[string]any{"cost": 1.0})
	apis       = op("OP04-041", "Character", []string{"Blue"}, map[string]any{"types_text": "East Blue", "cost": 1.0})
	blueNavy   = op("OP01-060", "Character", []string{"Blue"}, map[string]any{"types_text": "Navy", "cost": 1.0})
	pacifista  = op("OP01-075", "Character", []string{"Blue"}, map[string]any{"text": "Under the rules of this game, you may have any number of this card in your deck."})
)

func opDeck(leader domain.Card, cards ...domain.CardEntry) *domain.Deck {
	return &domain.Deck{LeaderCard: &leader, Cards: cards}
}

var (
	opStandard = &domain.Format{Code: "standard", RequiresLeader: true}
	before     = func() time.Time { return date("2026-11-24") }
	after      = func() time.Time { return date("2026-12-01") }
)

func TestOnePiece_LeaderNoVaEnElMazo(t *testing.T) {
	got := details(t, OnePieceSpec{}.ValidateDeck(opDeck(zoroLeader, e(redChar, 4), e(op("OP01-003", "Leader", []string{"Red"}, nil), 1)), opStandard))
	if got["cards.OP01-003"] != "leader_not_allowed_in_deck" || len(got) != 1 {
		t.Errorf("un Leader no va entre las 50: %v", got)
	}
}

func TestOnePiece_ColorDelLider(t *testing.T) {
	got := details(t, OnePieceSpec{}.ValidateDeck(opDeck(zoroLeader, e(redChar, 4), e(greenChar, 4)), opStandard))
	if got["cards.OP01-025"] != "color_not_in_leader" || len(got) != 1 {
		t.Errorf("una carta verde con líder rojo: %v", got)
	}
	// Líder de dos colores: admite cartas de cualquiera de los dos.
	if err := (OnePieceSpec{}).ValidateDeck(opDeck(luffyGR, e(redChar, 4), e(greenChar, 4)), opStandard); err != nil {
		t.Errorf("líder verde/rojo: %v", err)
	}
	// Multicolor (2-3-5): es de cada uno de sus colores; todos tienen que estar en el líder.
	multi := op("OP99-001", "Character", []string{"Green", "Red"}, nil)
	if got := details(t, OnePieceSpec{}.ValidateDeck(opDeck(zoroLeader, e(multi, 1)), opStandard)); got["cards.OP99-001"] != "color_not_in_leader" {
		t.Errorf("multicolor con un líder de un solo color: %v", got)
	}
}

func TestOnePiece_ReglasDelTextoDelLider(t *testing.T) {
	got := details(t, OnePieceSpec{}.ValidateDeck(opDeck(rayleigh, e(redChar, 4), e(redBig, 1)), opStandard))
	if got["cards.OP01-016"] != "leader_max_cost=5" || len(got) != 1 {
		t.Errorf("Rayleigh no admite costo 5 o más: %v", got)
	}
	got = details(t, OnePieceSpec{}.ValidateDeck(opDeck(imu, e(blackEvent, 1), e(blackCheap, 4)), opStandard))
	if got["cards.OP13-090"] != "leader_max_event_cost=2" || len(got) != 1 {
		t.Errorf("Imu no admite eventos de costo 2 o más: %v", got)
	}
	got = details(t, OnePieceSpec{}.ValidateDeck(opDeck(namiEB, e(apis, 4), e(blueNavy, 1)), opStandard))
	if got["cards.OP01-060"] != `leader_only_type=East Blue` || len(got) != 1 {
		t.Errorf("Nami P-117 solo admite East Blue: %v", got)
	}
}

func TestOnePiece_CopiasIlimitadasPorTexto(t *testing.T) {
	leader := op("OP01-060L", "Leader", []string{"Blue"}, nil)
	if err := (OnePieceSpec{}).ValidateDeck(opDeck(leader, e(pacifista, 20)), opStandard); err != nil {
		t.Errorf("Pacifista admite cualquier cantidad: %v", err)
	}
}

func TestOnePiece_Prohibidas(t *testing.T) {
	spec := OnePieceSpec{Now: after}
	nami := op("OP03-040", "Character", []string{"Blue"}, nil)
	blueLeader := op("OP03-022", "Leader", []string{"Blue"}, nil)
	got := details(t, spec.ValidateDeck(opDeck(blueLeader, e(nami, 1)), opStandard))
	if got["cards.OP03-040"] != "banned" {
		t.Errorf("Nami OP03-040 está prohibida: %v", got)
	}
	// También como líder.
	law := op("ST10-001", "Leader", []string{"Red", "Purple"}, nil)
	if got := details(t, spec.ValidateDeck(opDeck(law, e(redChar, 1)), opStandard)); got["leader"] != "banned" {
		t.Errorf("Law ST10-001 está prohibido como líder: %v", got)
	}
	// La lista rige en el formato oficial, no en otros.
	if err := spec.ValidateDeck(opDeck(blueLeader, e(nami, 1)), &domain.Format{Code: "rookie"}); err != nil {
		t.Errorf("fuera del formato oficial no se aplica: %v", err)
	}
}

func TestOnePiece_ParesProhibidosConFecha(t *testing.T) {
	bonney := op("EB05-001", "Character", []string{"Green"}, nil)
	deck := opDeck(luffyGR, e(bonney, 1))

	if err := (OnePieceSpec{Now: before}).ValidateDeck(deck, opStandard); err != nil {
		t.Errorf("antes del 27/11/2026 el par no rige: %v", err)
	}
	got := details(t, OnePieceSpec{Now: after}.ValidateDeck(deck, opStandard))
	if got["cards.EB05-001"] != "banned_pair=OP13-001" || got["leader"] != "banned_pair=EB05-001" {
		t.Errorf("Bonney con el Luffy OP13-001: %v", got)
	}

	annotated := bonney
	annotated.Attributes = map[string]any{"card_type": "Character", "colors": []string{"Green"}}
	OnePieceSpec{Now: after}.Annotate(&annotated)
	if with, _ := annotated.Attributes["banned_with"].([]string); len(with) != 2 {
		t.Errorf("Annotate marca los pares: %v", annotated.Attributes)
	}
}

func TestOnePiece_UnSoloLider(t *testing.T) {
	deck := opDeck(zoroLeader, e(redChar, 4))
	other := op("OP01-002", "Leader", []string{"Green", "Red"}, nil)
	deck.PartnerCard = &other
	if got := details(t, OnePieceSpec{}.ValidateDeck(deck, opStandard)); got["partner"] != "not_allowed_in_game" {
		t.Errorf("One Piece no admite un segundo líder: %v", got)
	}
}
