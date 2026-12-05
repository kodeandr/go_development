-- +goose Up
CREATE SCHEMA auth;
CREATE SCHEMA ledger;

CREATE TABLE auth.users (
    id text PRIMARY KEY,
    email text NOT NULL UNIQUE CHECK (email = lower(email)),
    password_hash bytea NOT NULL,
    salt bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ledger.owners (
    id text PRIMARY KEY,
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0)
);

CREATE TABLE ledger.budgets (
    owner_id text NOT NULL REFERENCES ledger.owners(id),
    category_key text NOT NULL,
    category text NOT NULL,
    month date NOT NULL CHECK (extract(day FROM month) = 1),
    limit_cents bigint NOT NULL CHECK (limit_cents > 0),
    PRIMARY KEY (owner_id, category_key, month)
);

CREATE TABLE ledger.expenses (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id text NOT NULL REFERENCES ledger.owners(id),
    category_key text NOT NULL,
    category text NOT NULL,
    cents bigint NOT NULL CHECK (cents > 0),
    description text NOT NULL,
    spent_on date NOT NULL,
    operation_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, operation_key)
);

CREATE INDEX expenses_owner_date ON ledger.expenses (owner_id, spent_on DESC, id DESC);
CREATE INDEX expenses_owner_category_date ON ledger.expenses (owner_id, category_key, spent_on);
CREATE INDEX budgets_owner_month ON ledger.budgets (owner_id, month, category_key);

CREATE TABLE ledger.imports (
    owner_id text NOT NULL REFERENCES ledger.owners(id),
    import_key text NOT NULL,
    digest bytea NOT NULL,
    PRIMARY KEY (owner_id, import_key)
);

GRANT USAGE ON SCHEMA auth TO cashcraft_auth;
GRANT SELECT, INSERT ON auth.users TO cashcraft_auth;
GRANT USAGE ON SCHEMA ledger TO cashcraft_ledger;
GRANT SELECT, INSERT, UPDATE ON ledger.owners, ledger.budgets TO cashcraft_ledger;
GRANT SELECT, INSERT ON ledger.expenses, ledger.imports TO cashcraft_ledger;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA ledger TO cashcraft_ledger;

-- +goose Down
DROP SCHEMA ledger CASCADE;
DROP SCHEMA auth CASCADE;
