-- Clientes: quien firma y paga. No son las empresas de transporte del tenant
-- (esas van en el alta de cada instancia), aunque la primera suele ser el
-- propio cliente.

-- +goose Up
CREATE TABLE customer (
    id             UUID        PRIMARY KEY,
    country_code   TEXT        NOT NULL,             -- PE: el tax_id es un RUC
    tax_id         TEXT        NOT NULL,
    legal_name     TEXT        NOT NULL,
    trade_name     TEXT        NOT NULL DEFAULT '',
    contact_name   TEXT        NOT NULL,             -- contacto comercial
    contact_email  TEXT        NOT NULL,
    contact_phone  TEXT        NOT NULL,
    notes          TEXT        NOT NULL DEFAULT '',
    is_active      BOOLEAN     NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX uq_customer_tax_id ON customer (country_code, tax_id);

CREATE TABLE customer_audit (
    id          UUID        PRIMARY KEY,
    entity      TEXT        NOT NULL,             -- customer
    entity_id   TEXT        NOT NULL,
    action      TEXT        NOT NULL,
    actor_type  TEXT        NOT NULL CHECK (actor_type IN ('user', 'anonymous', 'system')),
    actor_id    UUID,
    actor_name  TEXT,                             -- username al momento del cambio; NULL si no actuó un usuario
    changes     JSONB,
    request_id  TEXT        NOT NULL DEFAULT '',
    ip          TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_customer_audit_entity ON customer_audit (entity, entity_id, id DESC);

-- +goose Down
DROP TABLE customer_audit;
DROP TABLE customer;
