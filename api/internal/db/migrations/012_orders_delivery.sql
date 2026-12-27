-- Phase 15A: delivery attempts, delivered timestamp and digital manual fulfilment markers.

ALTER TABLE gift_orders
  ADD COLUMN delivered_at timestamptz,
  ADD COLUMN digital_fulfilled_at timestamptz;

COMMENT ON COLUMN gift_orders.delivered_at IS 'Set when status first becomes delivered. Never cleared by later status changes.';
COMMENT ON COLUMN gift_orders.digital_fulfilled_at IS 'Admin records manual arrangement of a digital gift without exposing recipient private data elsewhere.';

CREATE TABLE gift_order_delivery_attempts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  order_id uuid NOT NULL REFERENCES gift_orders (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  attempt_number integer NOT NULL,
  outcome text NOT NULL DEFAULT 'failed',
  note text NOT NULL DEFAULT '',
  actor_user_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT gift_order_delivery_attempts_outcome CHECK (outcome IN ('failed', 'rescheduled')),
  CONSTRAINT gift_order_delivery_attempts_number CHECK (attempt_number >= 1 AND attempt_number <= 99),
  CONSTRAINT gift_order_delivery_attempts_company_fk FOREIGN KEY (company_id) REFERENCES companies (id) ON DELETE RESTRICT,
  CONSTRAINT gift_order_delivery_attempts_once UNIQUE (order_id, attempt_number)
);

CREATE INDEX gift_order_delivery_attempts_order_idx ON gift_order_delivery_attempts (order_id, created_at);

CREATE TABLE gift_order_bulk_operations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  idempotency_key text NOT NULL,
  actor_user_id uuid NOT NULL,
  status text NOT NULL,
  note text NOT NULL DEFAULT '',
  order_count integer NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT gift_order_bulk_idempotency_unique UNIQUE (idempotency_key),
  CONSTRAINT gift_order_bulk_status CHECK (status IN ('selected', 'order_confirmed', 'packed', 'out_for_delivery', 'delivered'))
);

COMMENT ON TABLE gift_order_bulk_operations IS 'Replay-safe bulk status updates. Same idempotency key returns the stored outcome without re-applying.';

ALTER TABLE dashboard_alerts DROP CONSTRAINT dashboard_alerts_type_known;
ALTER TABLE dashboard_alerts ADD CONSTRAINT dashboard_alerts_type_known CHECK (event_type IN (
  'enquiry.created', 'campaign.submitted', 'payment.confirmed', 'issue.opened',
  'participation.corrected', 'participation.swapped', 'participation.added',
  'quotation.incremental', 'payment.exception', 'campaign.deadline_extended',
  'campaign.cancelled', 'campaign.closed', 'unused.calculated', 'settlement.recorded',
  'selection.confirmed', 'selection.stock_exception', 'selection.replaced',
  'selection.thank_you', 'selection.escalated',
  'order.status', 'order.delivery_failed', 'order.delivery_follow_up'
));

CREATE INDEX gift_orders_admin_list_idx ON gift_orders (company_id, campaign_id, status, updated_at DESC);