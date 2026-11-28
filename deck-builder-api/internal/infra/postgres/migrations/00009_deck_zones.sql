-- +goose Up
-- Sprint 7.5: partes del mazo. Yu-Gi-Oh! separa Main Deck, Extra Deck y Side
-- Deck, y la misma carta puede estar en el Main y en el Side a la vez.
ALTER TABLE deck_cards
    ADD COLUMN zone varchar(10) NOT NULL DEFAULT 'main'
        CHECK (zone IN ('main', 'extra', 'side'));
ALTER TABLE deck_cards DROP CONSTRAINT deck_cards_pkey;
ALTER TABLE deck_cards ADD PRIMARY KEY (deck_id, card_id, zone);

-- +goose Down
-- Vuelve a una sola parte: suma las copias de una carta en todas sus partes.
-- Toca filas de mazos: sin RLS (ver la nota de 00003).
SET row_security = off;
CREATE TEMP TABLE deck_cards_merged AS
    SELECT deck_id, card_id, SUM(quantity)::int AS quantity FROM deck_cards GROUP BY deck_id, card_id;
DELETE FROM deck_cards;
ALTER TABLE deck_cards DROP CONSTRAINT deck_cards_pkey;
ALTER TABLE deck_cards DROP COLUMN zone;
INSERT INTO deck_cards (deck_id, card_id, quantity) SELECT deck_id, card_id, quantity FROM deck_cards_merged;
ALTER TABLE deck_cards ADD PRIMARY KEY (deck_id, card_id);
DROP TABLE deck_cards_merged;
RESET row_security;
