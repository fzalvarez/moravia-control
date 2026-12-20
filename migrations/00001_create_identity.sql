-- Identity del personal interno: roles, usuarios, sesiones y el historial del
-- módulo. moravia-control es de una sola organización: no hay tenant.

-- +goose Up
CREATE TABLE role (
    id           UUID        PRIMARY KEY,
    name         TEXT        NOT NULL,
    description  TEXT        NOT NULL DEFAULT '',
    permissions  TEXT[]      NOT NULL,              -- códigos del catálogo; vacío en el rol de sistema (tiene todos)
    is_system    BOOLEAN     NOT NULL,              -- Administrador: no se edita ni se desactiva
    is_active    BOOLEAN     NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX uq_role_name   ON role (lower(name));
CREATE UNIQUE INDEX uq_role_system ON role (is_system) WHERE is_system;   -- un solo Administrador

-- "user" es palabra reservada de PostgreSQL.
CREATE TABLE app_user (
    id                    UUID        PRIMARY KEY,
    role_id               UUID        NOT NULL CONSTRAINT fk_app_user_role REFERENCES role (id),
    first_name            TEXT        NOT NULL,
    last_name             TEXT        NOT NULL,
    username              TEXT        NOT NULL CHECK (username = lower(username)),
    email                 TEXT        NOT NULL DEFAULT '',
    phone                 TEXT        NOT NULL DEFAULT '',
    password_hash         TEXT        NOT NULL,     -- bcrypt; la contraseña nunca se guarda
    must_change_password  BOOLEAN     NOT NULL,     -- contraseña temporal: al crear o resetear
    failed_logins         INT         NOT NULL DEFAULT 0,
    locked_until          TIMESTAMPTZ,
    last_login_at         TIMESTAMPTZ,
    is_active             BOOLEAN     NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL,
    updated_at            TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX uq_app_user_username ON app_user (username);
CREATE UNIQUE INDEX uq_app_user_email    ON app_user (lower(email)) WHERE email <> '';
CREATE INDEX idx_app_user_role ON app_user (role_id) WHERE is_active;

-- Una sesión por inicio de sesión. El refresh token es <session_id>.<secreto>:
-- se busca por id y se compara el hash del secreto. Rota en cada uso; el hash
-- anterior detecta un token robado y reusado.
CREATE TABLE user_session (
    id                           UUID        PRIMARY KEY,
    user_id                      UUID        NOT NULL CONSTRAINT fk_user_session_user REFERENCES app_user (id),
    refresh_token_hash           TEXT        NOT NULL,
    previous_refresh_token_hash  TEXT,
    ip                           TEXT        NOT NULL DEFAULT '',
    user_agent                   TEXT        NOT NULL DEFAULT '',
    created_at                   TIMESTAMPTZ NOT NULL,
    last_used_at                 TIMESTAMPTZ NOT NULL,
    expires_at                   TIMESTAMPTZ NOT NULL,
    revoked_at                   TIMESTAMPTZ
);
CREATE INDEX idx_user_session_user ON user_session (user_id) WHERE revoked_at IS NULL;

-- Historial del módulo: quién hizo qué sobre roles, usuarios y sesiones. Solo
-- se agrega; no tiene FK para sobrevivir a lo que describe.
CREATE TABLE identity_audit (
    id          UUID        PRIMARY KEY,          -- v7: ordenado por tiempo
    entity      TEXT        NOT NULL,             -- user, role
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
CREATE INDEX idx_identity_audit_entity ON identity_audit (entity, entity_id, id DESC);

-- +goose Down
DROP TABLE identity_audit;
DROP TABLE user_session;
DROP TABLE app_user;
DROP TABLE role;
