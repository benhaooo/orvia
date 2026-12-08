-- Agent 外观配置：引用角色库（internal/persona/characters）中的像素形象及配色，如 { "character": "cat", "variant": "orange" }。
-- 存量 Agent 默认分配 cat 形象，并按创建时间顺序轮流分配配色。

-- +goose Up
ALTER TABLE agents ADD COLUMN persona jsonb;
UPDATE agents a SET persona = jsonb_build_object('character', 'cat', 'variant', (ARRAY['orange', 'gray', 'black'])[1 + (r.n - 1) % 3])
FROM (SELECT id, row_number() OVER (PARTITION BY tenant_id ORDER BY created_at) AS n FROM agents) r
WHERE r.id = a.id;
ALTER TABLE agents ALTER COLUMN persona SET NOT NULL;

-- +goose Down
ALTER TABLE agents DROP COLUMN persona;
