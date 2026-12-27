-- Payment orders, authenticated provider events, captures, ledger and exceptions.
-- Amounts are integer paise. Currency is INR. Historical migrations are unchanged.

ALTER TABLE quotations DROP CONSTRAINT quotations_lifecycle_known;
ALTER TABLE quotations ADD CONSTRAINT quotations_lifecycle_known
  CHECK (lifecycle_status IN ('issued', 'cancelled', 'superseded', 'expired', 'settled'));

ALTER TABLE campaigns
  ADD COLUMN paid_at timestamptz,
  ADD COLUMN activated_at timestamptz,
  ADD COLUMN selection_deadline timestamptz;

ALTER TABLE payment_operations
  ADD COLUMN purpose text NOT NULL DEFAULT 'initial',
  ADD COLUMN quotation_version integer,
  ADD COLUMN campaign_id uuid,
  ADD COLUMN provider text NOT NULL DEFAULT 'unassigned',
  ADD COLUMN provider_order_id text,
  ADD COLUMN amount_paise bigint,
  ADD COLUMN currency text NOT NULL DEFAULT 'INR',
  ADD COLUMN idempotency_actor text NOT NULL DEFAULT '',
  ADD COLUMN idempotency_key text,
  ADD COLUMN request_hash text,
  ADD COLUMN uncertain boolean NOT NULL DEFAULT false,
  ADD COLUMN provider_status text NOT NULL DEFAULT '',
  ADD COLUMN checkout_acknowledged_at timestamptz,
  ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

ALTER TABLE payment_operations DROP CONSTRAINT payment_operations_status_known;
ALTER TABLE payment_operations ADD CONSTRAINT payment_operations_status_known
  CHECK (status IN ('reserving', 'pending', 'uncertain', 'captured', 'failed', 'abandoned', 'review'));
ALTER TABLE payment_operations ADD CONSTRAINT payment_operations_purpose_known
  CHECK (purpose IN ('initial', 'incremental'));
ALTER TABLE payment_operations ADD CONSTRAINT payment_operations_provider_known
  CHECK (provider IN ('unassigned', 'simulator', 'fixture', 'razorpay'));
ALTER TABLE payment_operations ADD CONSTRAINT payment_operations_currency_known
  CHECK (currency = 'INR');
ALTER TABLE payment_operations ADD CONSTRAINT payment_operations_amount_positive
  CHECK (amount_paise IS NULL OR amount_paise > 0);

CREATE UNIQUE INDEX payment_operations_provider_order_idx
  ON payment_operations (provider, provider_order_id)
  WHERE provider_order_id IS NOT NULL;
CREATE UNIQUE INDEX payment_operations_one_open_idx
  ON payment_operations (quotation_id)
  WHERE status IN ('reserving', 'pending', 'uncertain') AND purpose = 'initial';
CREATE UNIQUE INDEX payment_operations_idempotency_idx
  ON payment_operations (company_id, idempotency_actor, idempotency_key)
  WHERE idempotency_key IS NOT NULL;

CREATE TABLE provider_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  provider text NOT NULL,
  provider_event_id text NOT NULL,
  event_type text NOT NULL,
  provider_order_id text NOT NULL DEFAULT '',
  provider_payment_id text NOT NULL DEFAULT '',
  amount_paise bigint,
  currency text NOT NULL DEFAULT '',
  payload_sha256 bytea NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  processed_at timestamptz,
  disposition text NOT NULL DEFAULT 'received',
  CONSTRAINT provider_events_unique UNIQUE (provider, provider_event_id),
  CONSTRAINT provider_events_disposition_known CHECK (disposition IN ('received', 'applied', 'duplicate', 'review', 'ignored')),
  CONSTRAINT provider_events_hash_len CHECK (octet_length(payload_sha256) = 32)
);

CREATE INDEX provider_events_payment_idx ON provider_events (provider, provider_payment_id);

CREATE TABLE payment_captures (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  payment_operation_id uuid NOT NULL REFERENCES payment_operations (id) ON DELETE RESTRICT,
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  purpose text NOT NULL,
  quotation_version integer NOT NULL,
  provider text NOT NULL,
  provider_payment_id text NOT NULL,
  provider_order_id text NOT NULL,
  amount_paise bigint NOT NULL,
  currency text NOT NULL,
  captured_at timestamptz NOT NULL,
  effective boolean NOT NULL DEFAULT false,
  CONSTRAINT payment_captures_provider_payment UNIQUE (provider, provider_payment_id),
  CONSTRAINT payment_captures_currency CHECK (currency = 'INR'),
  CONSTRAINT payment_captures_amount_positive CHECK (amount_paise > 0),
  CONSTRAINT payment_captures_purpose CHECK (purpose IN ('initial', 'incremental')),
  CONSTRAINT payment_captures_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX payment_captures_one_effective_quote
  ON payment_captures (quotation_id) WHERE effective;
CREATE INDEX payment_captures_campaign_idx ON payment_captures (campaign_id, captured_at DESC);

CREATE TABLE ledger_entries (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  campaign_id uuid NOT NULL,
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  capture_id uuid NOT NULL REFERENCES payment_captures (id) ON DELETE RESTRICT,
  purpose text NOT NULL,
  direction text NOT NULL,
  amount_paise bigint NOT NULL,
  currency text NOT NULL DEFAULT 'INR',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT ledger_entries_capture_unique UNIQUE (capture_id),
  CONSTRAINT ledger_entries_direction CHECK (direction = 'credit'),
  CONSTRAINT ledger_entries_amount_positive CHECK (amount_paise > 0),
  CONSTRAINT ledger_entries_currency CHECK (currency = 'INR'),
  CONSTRAINT ledger_entries_purpose CHECK (purpose IN ('initial', 'incremental')),
  CONSTRAINT ledger_entries_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE TABLE payment_exceptions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid,
  campaign_id uuid,
  quotation_id uuid,
  provider text NOT NULL,
  provider_event_id text NOT NULL DEFAULT '',
  provider_payment_id text NOT NULL DEFAULT '',
  provider_order_id text NOT NULL DEFAULT '',
  reason text NOT NULL,
  amount_paise bigint,
  currency text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'open',
  notes text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT payment_exceptions_status CHECK (status IN ('open', 'reviewed')),
  CONSTRAINT payment_exceptions_reason_len CHECK (char_length(reason) BETWEEN 1 AND 80)
);

CREATE UNIQUE INDEX payment_exceptions_payment_reason_idx
  ON payment_exceptions (provider, provider_payment_id, reason)
  WHERE provider_payment_id <> '';

CREATE TABLE refund_references (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  capture_id uuid REFERENCES payment_captures (id) ON DELETE RESTRICT,
  provider_refund_id text NOT NULL,
  provider_payment_id text NOT NULL DEFAULT '',
  amount_paise bigint,
  currency text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'recorded',
  notes text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT refund_references_unique UNIQUE (provider_refund_id)
);

CREATE TABLE dispute_references (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  capture_id uuid REFERENCES payment_captures (id) ON DELETE RESTRICT,
  provider_dispute_id text NOT NULL,
  provider_payment_id text NOT NULL DEFAULT '',
  amount_paise bigint,
  currency text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'recorded',
  notes text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT dispute_references_unique UNIQUE (provider_dispute_id)
);

CREATE TABLE campaign_activations (
  campaign_id uuid PRIMARY KEY REFERENCES campaigns (id) ON DELETE RESTRICT,
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  capture_id uuid NOT NULL UNIQUE REFERENCES payment_captures (id) ON DELETE RESTRICT,
  activated_at timestamptz NOT NULL,
  selection_deadline timestamptz NOT NULL
);

CREATE TABLE funded_participations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  entitlement_paise bigint NOT NULL,
  purpose text NOT NULL DEFAULT 'initial',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT funded_participations_unique UNIQUE (campaign_id, recipient_id),
  CONSTRAINT funded_participations_amount CHECK (entitlement_paise >= 0),
  CONSTRAINT funded_participations_purpose CHECK (purpose IN ('initial', 'incremental')),
  CONSTRAINT funded_participations_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT funded_participations_recipient_fk FOREIGN KEY (recipient_id, company_id) REFERENCES recipients (id, company_id) ON DELETE RESTRICT
);

COMMENT ON TABLE payment_captures IS 'One provider payment. Effective is the single settlement for a quotation.';
COMMENT ON TABLE provider_events IS 'Authenticated provider events. The raw body is not stored; payload_sha256 identifies the bytes that were verified.';
COMMENT ON TABLE funded_participations IS 'Recipient entitlements prepared for a later selection phase. No gift choice is stored.';
COMMENT ON TABLE payment_operations IS 'Provider attempt boundary. Pending, reserving, uncertain, review and captured rows block unpaid edits.';
