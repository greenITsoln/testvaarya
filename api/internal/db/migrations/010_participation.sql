-- Post-payment participation changes. Financial snapshots stay immutable.
-- This migration does not seed delivery, GST, refund or voucher prices.

ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_known;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_known
  CHECK (status IN ('draft', 'awaiting_payment', 'live', 'closed', 'selection_closed', 'cancelled'));

ALTER TABLE campaigns
  ADD COLUMN arrival_from date,
  ADD COLUMN arrival_to date;

ALTER TABLE quotations
  ADD COLUMN purpose text NOT NULL DEFAULT 'initial',
  ADD COLUMN parent_quotation_id uuid REFERENCES quotations (id);

ALTER TABLE quotations ADD CONSTRAINT quotations_purpose_known
  CHECK (purpose IN ('initial', 'incremental'));
ALTER TABLE quotations ADD CONSTRAINT quotations_incremental_parent
  CHECK (purpose <> 'incremental' OR parent_quotation_id IS NOT NULL);

CREATE OR REPLACE FUNCTION reject_quotation_financial_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.id IS DISTINCT FROM OLD.id
     OR NEW.company_id IS DISTINCT FROM OLD.company_id
     OR NEW.campaign_id IS DISTINCT FROM OLD.campaign_id
     OR NEW.reference IS DISTINCT FROM OLD.reference
     OR NEW.version IS DISTINCT FROM OLD.version
     OR NEW.currency IS DISTINCT FROM OLD.currency
     OR NEW.gift_subtotal_paise IS DISTINCT FROM OLD.gift_subtotal_paise
     OR NEW.delivery_paise IS DISTINCT FROM OLD.delivery_paise
     OR NEW.taxable_paise IS DISTINCT FROM OLD.taxable_paise
     OR NEW.rate_bps IS DISTINCT FROM OLD.rate_bps
     OR NEW.tax_paise IS DISTINCT FROM OLD.tax_paise
     OR NEW.total_paise IS DISTINCT FROM OLD.total_paise
     OR NEW.recipient_count IS DISTINCT FROM OLD.recipient_count
     OR NEW.delivery_mode IS DISTINCT FROM OLD.delivery_mode
     OR NEW.campaign_ref IS DISTINCT FROM OLD.campaign_ref
     OR NEW.campaign_name IS DISTINCT FROM OLD.campaign_name
     OR NEW.company_name IS DISTINCT FROM OLD.company_name
     OR NEW.po_number IS DISTINCT FROM OLD.po_number
     OR NEW.pricing_profile IS DISTINCT FROM OLD.pricing_profile
     OR NEW.pricing_version IS DISTINCT FROM OLD.pricing_version
     OR NEW.tax_label IS DISTINCT FROM OLD.tax_label
     OR NEW.rounding IS DISTINCT FROM OLD.rounding
     OR NEW.billing IS DISTINCT FROM OLD.billing
     OR NEW.calculation IS DISTINCT FROM OLD.calculation
     OR NEW.supplier IS DISTINCT FROM OLD.supplier
     OR NEW.issued_at IS DISTINCT FROM OLD.issued_at
     OR NEW.expires_at IS DISTINCT FROM OLD.expires_at
     OR NEW.created_by IS DISTINCT FROM OLD.created_by
     OR NEW.purpose IS DISTINCT FROM OLD.purpose
     OR NEW.parent_quotation_id IS DISTINCT FROM OLD.parent_quotation_id THEN
    RAISE EXCEPTION 'quotation financial snapshot is immutable';
  END IF;
  RETURN NEW;
END;
$$;

ALTER TABLE campaign_participants
  ADD COLUMN lifecycle text NOT NULL DEFAULT 'active',
  ADD COLUMN funding_batch_id uuid;

ALTER TABLE campaign_participants DROP CONSTRAINT campaign_participants_unique;
ALTER TABLE campaign_participants ADD CONSTRAINT campaign_participants_lifecycle_known
  CHECK (lifecycle IN ('active', 'pending_funding', 'replaced', 'withdrawn'));

CREATE UNIQUE INDEX campaign_participants_current_idx
  ON campaign_participants (campaign_id, recipient_id)
  WHERE lifecycle IN ('active', 'pending_funding');

ALTER TABLE funded_participations
  ADD COLUMN state text NOT NULL DEFAULT 'funded';

ALTER TABLE funded_participations ADD CONSTRAINT funded_participations_state_known
  CHECK (state IN ('funded', 'selected', 'expired', 'superseded', 'settled'));

CREATE INDEX funded_participations_state_idx ON funded_participations (campaign_id, state);

CREATE TABLE campaign_contacts (
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  email text NOT NULL,
  phone text NOT NULL,
  email_verified_at timestamptz,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (campaign_id, recipient_id),
  CONSTRAINT campaign_contacts_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT campaign_contacts_recipient_fk FOREIGN KEY (recipient_id, company_id) REFERENCES recipients (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT campaign_contacts_email_len CHECK (char_length(email) BETWEEN 3 AND 254),
  CONSTRAINT campaign_contacts_phone_len CHECK (char_length(btrim(phone)) BETWEEN 1 AND 32)
);

CREATE UNIQUE INDEX campaign_contacts_email_idx ON campaign_contacts (campaign_id, email);

CREATE TABLE contact_corrections (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  previous_email text NOT NULL,
  new_email text NOT NULL,
  previous_phone text NOT NULL,
  new_phone text NOT NULL,
  actor_user_id uuid REFERENCES users (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT contact_corrections_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE INDEX contact_corrections_campaign_idx ON contact_corrections (campaign_id, created_at DESC);

CREATE TABLE participant_replacements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  from_recipient_id uuid NOT NULL,
  to_recipient_id uuid NOT NULL,
  entitlement_paise bigint NOT NULL,
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  actor_user_id uuid REFERENCES users (id) ON DELETE RESTRICT,
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT participant_replacements_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT participant_replacements_amount CHECK (entitlement_paise >= 0),
  CONSTRAINT participant_replacements_reason_len CHECK (char_length(btrim(reason)) BETWEEN 1 AND 500),
  CONSTRAINT participant_replacements_distinct CHECK (from_recipient_id <> to_recipient_id)
);

CREATE INDEX participant_replacements_campaign_idx ON participant_replacements (campaign_id, created_at DESC);

CREATE TABLE funding_batches (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  quotation_id uuid UNIQUE REFERENCES quotations (id) ON DELETE RESTRICT,
  status text NOT NULL,
  idempotency_key text,
  request_hash text NOT NULL DEFAULT '',
  created_by uuid REFERENCES users (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT funding_batches_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT funding_batches_status_known CHECK (status IN ('quoted', 'funded', 'cancelled'))
);

CREATE UNIQUE INDEX funding_batches_idempotency_idx
  ON funding_batches (company_id, idempotency_key)
  WHERE idempotency_key IS NOT NULL;

ALTER TABLE campaign_participants
  ADD CONSTRAINT campaign_participants_batch_fk FOREIGN KEY (funding_batch_id) REFERENCES funding_batches (id) ON DELETE RESTRICT;

CREATE TABLE funding_batch_members (
  batch_id uuid NOT NULL REFERENCES funding_batches (id) ON DELETE RESTRICT,
  recipient_id uuid NOT NULL REFERENCES recipients (id) ON DELETE RESTRICT,
  band_id uuid NOT NULL REFERENCES budget_bands (id) ON DELETE RESTRICT,
  amount_paise bigint NOT NULL,
  PRIMARY KEY (batch_id, recipient_id),
  CONSTRAINT funding_batch_members_amount CHECK (amount_paise >= 0)
);

CREATE TABLE deadline_extensions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  previous_deadline timestamptz NOT NULL,
  revised_deadline timestamptz NOT NULL,
  previous_arrival_from date,
  previous_arrival_to date,
  revised_arrival_from date NOT NULL,
  revised_arrival_to date NOT NULL,
  actor_user_id uuid REFERENCES users (id) ON DELETE RESTRICT,
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT deadline_extensions_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT deadline_extensions_later CHECK (revised_deadline > previous_deadline),
  CONSTRAINT deadline_extensions_reason_len CHECK (char_length(btrim(reason)) BETWEEN 1 AND 500)
);

CREATE INDEX deadline_extensions_campaign_idx ON deadline_extensions (campaign_id, created_at DESC);

CREATE TABLE campaign_cancellations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id uuid NOT NULL UNIQUE REFERENCES campaigns (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  actor_user_id uuid REFERENCES users (id) ON DELETE RESTRICT,
  reason text NOT NULL,
  funded_count integer NOT NULL,
  selected_count integer NOT NULL,
  pending_count integer NOT NULL,
  captured_paise bigint NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT campaign_cancellations_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT campaign_cancellations_reason_len CHECK (char_length(btrim(reason)) BETWEEN 1 AND 500),
  CONSTRAINT campaign_cancellations_counts CHECK (funded_count >= 0 AND selected_count >= 0 AND pending_count >= 0 AND captured_paise >= 0)
);

CREATE TABLE unused_calculations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  cutoff_at timestamptz NOT NULL,
  gift_principal_paise bigint NOT NULL,
  participant_count integer NOT NULL,
  preference text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT unused_calculations_once UNIQUE (campaign_id, cutoff_at),
  CONSTRAINT unused_calculations_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT unused_calculations_amount CHECK (gift_principal_paise >= 0 AND participant_count >= 0),
  CONSTRAINT unused_calculations_preference CHECK (preference IN ('voucher', 'refund'))
);

CREATE TABLE manual_settlements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL UNIQUE,
  settlement_type text NOT NULL,
  status text NOT NULL,
  amount_paise bigint NOT NULL,
  external_reference text NOT NULL DEFAULT '',
  notes text NOT NULL DEFAULT '',
  policy_profile text NOT NULL,
  policy_version integer NOT NULL,
  actor_user_id uuid REFERENCES users (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  completed_at timestamptz,
  CONSTRAINT manual_settlements_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT manual_settlements_type CHECK (settlement_type IN ('voucher', 'refund')),
  CONSTRAINT manual_settlements_status CHECK (status IN ('pending_review', 'pending_action', 'completed')),
  CONSTRAINT manual_settlements_amount CHECK (amount_paise >= 0),
  CONSTRAINT manual_settlements_completed CHECK (status <> 'completed' OR (completed_at IS NOT NULL AND char_length(btrim(external_reference)) > 0))
);

CREATE TABLE operational_exceptions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid,
  campaign_id uuid,
  kind text NOT NULL,
  status text NOT NULL DEFAULT 'open',
  notes text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT operational_exceptions_status CHECK (status IN ('open', 'reviewed')),
  CONSTRAINT operational_exceptions_kind_len CHECK (char_length(kind) BETWEEN 1 AND 80)
);

CREATE UNIQUE INDEX operational_exceptions_open_idx
  ON operational_exceptions (campaign_id, kind)
  WHERE status = 'open' AND campaign_id IS NOT NULL;

CREATE TABLE gift_commitments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  funded_participation_id uuid NOT NULL UNIQUE REFERENCES funded_participations (id) ON DELETE RESTRICT,
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  committed_at timestamptz NOT NULL,
  CONSTRAINT gift_commitments_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT gift_commitments_once UNIQUE (campaign_id, recipient_id)
);

CREATE UNIQUE INDEX payment_operations_one_open_incremental_idx
  ON payment_operations (quotation_id)
  WHERE status IN ('reserving', 'pending', 'uncertain') AND purpose = 'incremental';

ALTER TABLE dashboard_alerts DROP CONSTRAINT dashboard_alerts_type_known;
ALTER TABLE dashboard_alerts ADD CONSTRAINT dashboard_alerts_type_known CHECK (event_type IN (
  'enquiry.created', 'campaign.submitted', 'payment.confirmed', 'issue.opened',
  'participation.corrected', 'participation.swapped', 'participation.added',
  'quotation.incremental', 'payment.exception', 'campaign.deadline_extended',
  'campaign.cancelled', 'campaign.closed', 'unused.calculated', 'settlement.recorded'
));

COMMENT ON TABLE campaign_contacts IS 'Campaign-specific contact. A master recipient edit does not change this row.';
COMMENT ON TABLE participant_replacements IS 'Same-budget swap history. The original funded row is superseded and is not deleted.';
COMMENT ON TABLE funding_batches IS 'Late joiners stay unfunded until the incremental quotation is captured.';
COMMENT ON TABLE unused_calculations IS 'Historical unused gift principal at a deadline. It is not a cash refund.';
COMMENT ON TABLE manual_settlements IS 'Admin-recorded voucher or refund outcome. No provider refund or voucher purchase is made.';
COMMENT ON TABLE gift_commitments IS 'Phase 14 selection lock. One commitment consumes one funded participation.';
