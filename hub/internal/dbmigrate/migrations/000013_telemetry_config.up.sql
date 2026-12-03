-- OpenTelemetry (OTLP/HTTP) telemetry export settings, single-row config with optimistic locking.
CREATE TABLE telemetry_config (
    id integer PRIMARY KEY CHECK (id = 1),
    config_json text NOT NULL DEFAULT '{}',
    secrets_ciphertext text NOT NULL DEFAULT '',
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0)
);
INSERT INTO telemetry_config (id) VALUES (1);
