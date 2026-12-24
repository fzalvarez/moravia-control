-- Condominios de Moravia (spec 019): cada uno pertenece a un cliente (D-141)
-- y tiene su plan. Su base, su registro y su estado (activo o suspendido)
-- viven en moravia-backend; aquí solo el vínculo comercial.

-- +goose Up
CREATE TABLE condominium (
    id              UUID        PRIMARY KEY,
    customer_id     UUID        NOT NULL REFERENCES customer (id),
    slug            TEXT        NOT NULL,             -- dirección: <slug>.odyssoft.com
    name            TEXT        NOT NULL,
    plan            TEXT        NOT NULL CHECK (plan IN ('free', 'pro', 'max')),
    admin_username  TEXT        NOT NULL DEFAULT '',  -- primer administrador
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX uq_condominium_slug ON condominium (slug);
CREATE INDEX idx_condominium_customer ON condominium (customer_id);

CREATE TABLE condominium_audit (
    id          UUID        PRIMARY KEY,
    entity      TEXT        NOT NULL,             -- condominium
    entity_id   TEXT        NOT NULL,
    action      TEXT        NOT NULL,
    actor_type  TEXT        NOT NULL CHECK (actor_type IN ('user', 'anonymous', 'system')),
    actor_id    UUID,
    actor_name  TEXT,
    changes     JSONB,
    request_id  TEXT        NOT NULL DEFAULT '',
    ip          TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_condominium_audit_entity ON condominium_audit (entity, entity_id, id DESC);

-- +goose Down
DROP TABLE condominium_audit;
DROP TABLE condominium;
