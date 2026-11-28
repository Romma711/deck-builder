-- +goose Up
-- Sprint 7.3: el GameSpec de Pokémon pasa de un solo `energy_type` a la lista
-- `types` (1 o 2 tipos, incluido Fairy), como la trae TCGdex.
UPDATE cards
SET attributes = (attributes - 'energy_type')
    || jsonb_build_object('types', jsonb_build_array(attributes -> 'energy_type'))
WHERE game_id = (SELECT id FROM games WHERE code = 'pokemon')
  AND attributes ->> 'kind' = 'pokemon'
  AND attributes ? 'energy_type'
  AND NOT attributes ? 'types';

-- +goose Down
UPDATE cards
SET attributes = (attributes - 'types')
    || jsonb_build_object('energy_type', attributes -> 'types' -> 0)
WHERE game_id = (SELECT id FROM games WHERE code = 'pokemon')
  AND attributes ->> 'kind' = 'pokemon'
  AND jsonb_typeof(attributes -> 'types') = 'array'
  AND jsonb_array_length(attributes -> 'types') > 0;
