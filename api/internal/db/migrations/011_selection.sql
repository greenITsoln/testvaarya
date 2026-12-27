-- Employee gift selection, private delivery, orders and acknowledgements.
-- Financial entitlements stay on funded_participations. This migration does not price gifts.

CREATE TABLE order_reference_counters (
  business_year integer PRIMARY KEY,
  last_number integer NOT NULL,
  CONSTRAINT order_reference_counters_year CHECK (business_year >= 2000),
  CONSTRAINT order_reference_counters_number CHECK (last_number >= 0)
);

COMMENT ON TABLE order_reference_counters IS 'Per Asia/Kolkata year sequence for ORD-YYYY-NNN. Never derive the next value by counting orders.';

CREATE TABLE gift_selections (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  funded_participation_id uuid NOT NULL REFERENCES funded_participations (id) ON DELETE RESTRICT,
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  product_id uuid NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
  product_name text NOT NULL,
  variant_id uuid,
  variant_label text NOT NULL DEFAULT '',
  bundle_contents text[] NOT NULL DEFAULT '{}',
  branding_ref text NOT NULL DEFAULT '',
  delivery_mode text NOT NULL,
  status text NOT NULL,
  needs_reselection boolean NOT NULL DEFAULT false,
  version integer NOT NULL,
  confirmed_at timestamptz NOT NULL,
  superseded_at timestamptz,
  CONSTRAINT gift_selections_status_known CHECK (status IN ('active', 'historical')),
  CONSTRAINT gift_selections_mode_known CHECK (delivery_mode IN ('individual', 'office', 'digital')),
  CONSTRAINT gift_selections_version_positive CHECK (version >= 1),
  CONSTRAINT gift_selections_name_len CHECK (char_length(btrim(product_name)) BETWEEN 1 AND 160),
  CONSTRAINT gift_selections_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT gift_selections_variant_fk FOREIGN KEY (variant_id) REFERENCES product_variants (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX gift_selections_one_active_idx
  ON gift_selections (funded_participation_id)
  WHERE status = 'active';

CREATE INDEX gift_selections_product_idx ON gift_selections (product_id) WHERE status = 'active';

COMMENT ON TABLE gift_selections IS 'Immutable gift snapshot for one confirmation. A replacement adds a new version and marks the previous row historical.';

CREATE TABLE gift_orders (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  reference text NOT NULL,
  selection_id uuid NOT NULL REFERENCES gift_selections (id) ON DELETE RESTRICT,
  funded_participation_id uuid NOT NULL UNIQUE REFERENCES funded_participations (id) ON DELETE RESTRICT,
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  status text NOT NULL,
  committed_at timestamptz,
  delivery_window text NOT NULL DEFAULT '',
  idempotency_key text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT gift_orders_reference_unique UNIQUE (reference),
  CONSTRAINT gift_orders_status_known CHECK (status IN ('selected', 'order_confirmed', 'packed', 'out_for_delivery', 'delivered')),
  CONSTRAINT gift_orders_reference_len CHECK (char_length(reference) BETWEEN 8 AND 20),
  CONSTRAINT gift_orders_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX gift_orders_idempotency_idx
  ON gift_orders (funded_participation_id, idempotency_key)
  WHERE idempotency_key <> '';

CREATE INDEX gift_orders_recipient_idx ON gift_orders (recipient_id, created_at DESC);

COMMENT ON COLUMN gift_orders.committed_at IS 'Set the first time status reaches Order confirmed or later. Later status changes never clear it.';

CREATE TRIGGER gift_orders_set_updated_at
BEFORE UPDATE ON gift_orders
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE gift_order_status_history (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  order_id uuid NOT NULL REFERENCES gift_orders (id) ON DELETE RESTRICT,
  status text NOT NULL,
  actor_user_id uuid,
  note text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT gift_order_status_history_status CHECK (status IN ('selected', 'order_confirmed', 'packed', 'out_for_delivery', 'delivered'))
);

CREATE INDEX gift_order_status_history_idx ON gift_order_status_history (order_id, created_at);

CREATE TABLE private_deliveries (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  selection_id uuid NOT NULL UNIQUE REFERENCES gift_selections (id) ON DELETE RESTRICT,
  order_id uuid NOT NULL REFERENCES gift_orders (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  recipient_name text NOT NULL,
  phone text NOT NULL,
  alternate_phone text NOT NULL DEFAULT '',
  line1 text NOT NULL,
  line2 text NOT NULL DEFAULT '',
  landmark text NOT NULL DEFAULT '',
  city text NOT NULL,
  state text NOT NULL,
  pin text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT private_deliveries_pin CHECK (pin ~ '^[0-9]{6}$'),
  CONSTRAINT private_deliveries_name_len CHECK (char_length(btrim(recipient_name)) BETWEEN 1 AND 120),
  CONSTRAINT private_deliveries_line_len CHECK (char_length(btrim(line1)) BETWEEN 1 AND 120)
);

COMMENT ON TABLE private_deliveries IS 'Recipient-confirmed home address. Company HR APIs, exports and dashboards must not read this table.';

CREATE TABLE office_delivery_snapshots (
  selection_id uuid PRIMARY KEY REFERENCES gift_selections (id) ON DELETE RESTRICT,
  office_id uuid NOT NULL,
  label text NOT NULL,
  line1 text NOT NULL,
  line2 text NOT NULL DEFAULT '',
  city text NOT NULL,
  state text NOT NULL,
  pin text NOT NULL,
  contact_name text NOT NULL DEFAULT '',
  contact_phone text NOT NULL DEFAULT ''
);

COMMENT ON TABLE office_delivery_snapshots IS 'Office address copied at confirmation so a later company profile edit does not move a confirmed order.';

CREATE TABLE stock_exceptions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  selection_id uuid NOT NULL REFERENCES gift_selections (id) ON DELETE RESTRICT,
  order_id uuid NOT NULL REFERENCES gift_orders (id) ON DELETE RESTRICT,
  product_id uuid NOT NULL,
  phase text NOT NULL,
  status text NOT NULL DEFAULT 'open',
  created_at timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz,
  CONSTRAINT stock_exceptions_phase_known CHECK (phase IN ('pre_commitment', 'post_commitment')),
  CONSTRAINT stock_exceptions_status_known CHECK (status IN ('open', 'resolved', 'escalated')),
  CONSTRAINT stock_exceptions_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX stock_exceptions_open_selection_idx
  ON stock_exceptions (selection_id)
  WHERE status = 'open';

CREATE TABLE reselections (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  stock_exception_id uuid NOT NULL REFERENCES stock_exceptions (id) ON DELETE RESTRICT,
  previous_selection_id uuid NOT NULL UNIQUE REFERENCES gift_selections (id) ON DELETE RESTRICT,
  replacement_selection_id uuid NOT NULL UNIQUE REFERENCES gift_selections (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE reselections IS 'One replacement for one pre-commitment stock exception. It does not create another entitlement.';

CREATE TABLE thank_you_acknowledgements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  funded_participation_id uuid NOT NULL REFERENCES funded_participations (id) ON DELETE RESTRICT,
  message text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT thank_you_once UNIQUE (campaign_id, recipient_id),
  CONSTRAINT thank_you_message_len CHECK (char_length(message) BETWEEN 1 AND 280),
  CONSTRAINT thank_you_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

COMMENT ON TABLE thank_you_acknowledgements IS 'One predefined acknowledgement per participant. It is visible to that company HR representative and is not emailed.';

ALTER TABLE dashboard_alerts DROP CONSTRAINT dashboard_alerts_type_known;
ALTER TABLE dashboard_alerts ADD CONSTRAINT dashboard_alerts_type_known CHECK (event_type IN (
  'enquiry.created', 'campaign.submitted', 'payment.confirmed', 'issue.opened',
  'participation.corrected', 'participation.swapped', 'participation.added',
  'quotation.incremental', 'payment.exception', 'campaign.deadline_extended',
  'campaign.cancelled', 'campaign.closed', 'unused.calculated', 'settlement.recorded',
  'selection.confirmed', 'selection.stock_exception', 'selection.replaced',
  'selection.thank_you', 'selection.escalated'
));
