CREATE TABLE services (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    host text NOT NULL,
    port integer NOT NULL CHECK (port BETWEEN 1 AND 65535),
    owner text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    renewal_in_progress boolean NOT NULL DEFAULT false,
    renewal_note text NOT NULL DEFAULT '',
    current_certificate_id bigint,
    last_check_id bigint,
    last_success_at timestamptz,
    UNIQUE (host, port)
);

CREATE TABLE certificates (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    service_id bigint NOT NULL REFERENCES services(id),
    fingerprint_sha256 text NOT NULL,
    serial_number text NOT NULL,
    subject text NOT NULL,
    issuer text NOT NULL,
    dns_names text[] NOT NULL,
    ip_addresses text[] NOT NULL,
    not_before timestamptz NOT NULL,
    not_after timestamptz NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (service_id, fingerprint_sha256),
    UNIQUE (service_id, id)
);

CREATE TABLE checks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    service_id bigint NOT NULL REFERENCES services(id),
    certificate_id bigint,
    checked_at timestamptz NOT NULL DEFAULT now(),
    success boolean NOT NULL,
    error text NOT NULL DEFAULT '',
    source text NOT NULL CHECK (source IN ('initial', 'manual', 'scheduled')),
    CHECK ((success AND certificate_id IS NOT NULL AND error = '') OR (NOT success AND certificate_id IS NULL AND error <> '')),
    FOREIGN KEY (service_id, certificate_id) REFERENCES certificates(service_id, id),
    UNIQUE (service_id, id)
);

ALTER TABLE services ADD FOREIGN KEY (id, current_certificate_id) REFERENCES certificates(service_id, id);
ALTER TABLE services ADD FOREIGN KEY (id, last_check_id) REFERENCES checks(service_id, id);

CREATE TABLE events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    service_id bigint NOT NULL REFERENCES services(id),
    kind text NOT NULL CHECK (kind IN ('created', 'updated', 'renewal_started', 'renewal_updated', 'certificate_discovered', 'certificate_replaced', 'archived')),
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    previous_certificate_id bigint,
    certificate_id bigint,
    FOREIGN KEY (service_id, previous_certificate_id) REFERENCES certificates(service_id, id),
    FOREIGN KEY (service_id, certificate_id) REFERENCES certificates(service_id, id)
);

CREATE INDEX checks_service_history ON checks(service_id, id DESC);
CREATE INDEX events_service_history ON events(service_id, id DESC);
CREATE INDEX certificates_service_history ON certificates(service_id, id DESC);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    credential_hash bytea NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_expiry ON sessions(expires_at);
