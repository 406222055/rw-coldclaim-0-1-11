CREATE TABLE coldchain_claims (
    id TEXT PRIMARY KEY,
    shipment_no TEXT NOT NULL UNIQUE,
    store_name TEXT NOT NULL,
    contact_name TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('temperature', 'delay', 'package_damage', 'shortage')),
    temperature_celsius REAL NOT NULL,
    requested_amount REAL NOT NULL CHECK (requested_amount > 0),
    description TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'pending_review', 'approved', 'rejected', 'more_info')),
    approved_amount REAL NOT NULL DEFAULT 0 CHECK (approved_amount >= 0),
    handler_note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_coldchain_claims_status ON coldchain_claims(status);
CREATE INDEX idx_coldchain_claims_event_type ON coldchain_claims(event_type);
CREATE INDEX idx_coldchain_claims_created_at ON coldchain_claims(created_at);

CREATE TABLE operation_records (
    id TEXT PRIMARY KEY,
    claim_id TEXT NOT NULL REFERENCES coldchain_claims(id),
    action TEXT NOT NULL,
    operator TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX idx_operation_records_claim_id ON operation_records(claim_id);

CREATE TABLE app_config (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

INSERT INTO app_config (key, value) VALUES ('threshold', '5000');

INSERT INTO coldchain_claims (
    id, shipment_no, store_name, contact_name, event_type,
    temperature_celsius, requested_amount, description, status,
    approved_amount, handler_note, created_at, updated_at
) VALUES (
    'CLM-20260621-0001', 'SHIP-DEMO-001', 'Demo Store', 'Demo Contact',
    'temperature', 9.8, 860.00,
    'Frozen goods arrived above agreed temperature for 42 minutes.',
    'pending', 0, '',
    '2026-06-21T09:00:00+08:00', '2026-06-21T09:00:00+08:00'
);
