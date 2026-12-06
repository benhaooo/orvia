-- How each agent looks: a pixel character from the library (internal/persona/characters) and one of its colourways,
-- { "character": "cat", "variant": "orange" }. Existing agents get the cat, the colourways in turn by age.

-- +goose Up
ALTER TABLE agents ADD COLUMN persona jsonb;
UPDATE agents a SET persona = jsonb_build_object('character', 'cat', 'variant', (ARRAY['orange', 'gray', 'black'])[1 + (r.n - 1) % 3])
FROM (SELECT id, row_number() OVER (PARTITION BY tenant_id ORDER BY created_at) AS n FROM agents) r
WHERE r.id = a.id;
ALTER TABLE agents ALTER COLUMN persona SET NOT NULL;

-- +goose Down
ALTER TABLE agents DROP COLUMN persona;
