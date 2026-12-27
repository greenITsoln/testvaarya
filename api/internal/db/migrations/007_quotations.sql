-- Quotations, immutable financial snapshots and payment-only finance capabilities.
-- Commercial rates are not seeded here. Missing pricing blocks submission.
-- This migration does not create a payment-provider integration.

CREATE TABLE quotation_reference_counters (
  business_year integer PRIMARY KEY,
  last_number integer NOT NULL,
  CONSTRAINT quotation_reference_counters_year CHECK (business_year >= 2000),
  CONSTRAINT quotation_reference_counters_number CHECK (last_number >= 0)
);

COMMENT ON TABLE quotation_reference_counters IS 'Per business-year sequence for QTE-YYYY-NNN. Never derive the next value by counting quotations.';

CREATE TABLE quotations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  reference text NOT NULL,
  version integer NOT NULL,
  lifecycle_status text NOT NULL DEFAULT 'issued',
  lifecycle_changed_at timestamptz NOT NULL DEFAULT now(),
  cancel_reason text NOT NULL DEFAULT '',
  currency text NOT NULL DEFAULT 'INR',
  gift_subtotal_paise bigint NOT NULL,
  delivery_paise bigint NOT NULL,
  taxable_paise bigint NOT NULL,
  rate_bps integer NOT NULL,
  tax_paise bigint NOT NULL,
  total_paise bigint NOT NULL,
  recipient_count integer NOT NULL,
  delivery_mode text NOT NULL,
  campaign_ref text NOT NULL,
  campaign_name text NOT NULL,
  company_name text NOT NULL,
  po_number text NOT NULL DEFAULT '',
  pricing_profile text NOT NULL,
  pricing_version integer NOT NULL,
  tax_label text NOT NULL,
  rounding text NOT NULL,
  billing jsonb NOT NULL,
  calculation jsonb NOT NULL,
  supplier jsonb NOT NULL,
  issued_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  created_by uuid REFERENCES users (id) ON DELETE RESTRICT,
  CONSTRAINT quotations_reference_unique UNIQUE (reference),
  CONSTRAINT quotations_campaign_version UNIQUE (campaign_id, version),
  CONSTRAINT quotations_campaign_company_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT quotations_version_positive CHECK (version >= 1),
  CONSTRAINT quotations_lifecycle_known CHECK (lifecycle_status IN ('issued', 'cancelled', 'superseded', 'expired')),
  CONSTRAINT quotations_currency_inr CHECK (currency = 'INR'),
  CONSTRAINT quotations_money_nonnegative CHECK (
    gift_subtotal_paise >= 0 AND delivery_paise >= 0 AND taxable_paise >= 0 AND tax_paise >= 0 AND total_paise >= 0
  ),
  CONSTRAINT quotations_total_identity CHECK (total_paise = gift_subtotal_paise + delivery_paise + tax_paise),
  CONSTRAINT quotations_rate_range CHECK (rate_bps >= 0 AND rate_bps <= 10000),
  CONSTRAINT quotations_recipients_positive CHECK (recipient_count >= 1),
  CONSTRAINT quotations_delivery_known CHECK (delivery_mode IN ('individual', 'office')),
  CONSTRAINT quotations_profile_known CHECK (pricing_profile IN ('local_fixture', 'approved')),
  CONSTRAINT quotations_rounding_known CHECK (rounding = 'half_up'),
  CONSTRAINT quotations_expiry_after_issue CHECK (expires_at > issued_at),
  CONSTRAINT quotations_objects CHECK (
    jsonb_typeof(billing) = 'object' AND jsonb_typeof(calculation) = 'object' AND jsonb_typeof(supplier) = 'object'
  )
);

CREATE UNIQUE INDEX quotations_one_issued_idx ON quotations (campaign_id) WHERE lifecycle_status = 'issued';
CREATE INDEX quotations_company_idx ON quotations (company_id, issued_at DESC);
CREATE INDEX quotations_expiry_idx ON quotations (expires_at) WHERE lifecycle_status = 'issued';

CREATE FUNCTION reject_quotation_financial_change() RETURNS trigger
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
     OR NEW.created_by IS DISTINCT FROM OLD.created_by THEN
    RAISE EXCEPTION 'quotation financial snapshot is immutable';
  END IF;
  RETURN NEW;
END;
$$;

CREATE TRIGGER quotations_immutable
BEFORE UPDATE ON quotations
FOR EACH ROW EXECUTE FUNCTION reject_quotation_financial_change();

CREATE FUNCTION reject_quotation_delete() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'quotation financial snapshot is immutable';
END;
$$;

CREATE TRIGGER quotations_no_delete
BEFORE DELETE ON quotations
FOR EACH ROW EXECUTE FUNCTION reject_quotation_delete();

CREATE TABLE quotation_lines (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  kind text NOT NULL,
  label text NOT NULL,
  quantity integer NOT NULL,
  unit_paise bigint NOT NULL,
  amount_paise bigint NOT NULL,
  sort_order integer NOT NULL,
  CONSTRAINT quotation_lines_kind_known CHECK (kind IN ('band', 'delivery', 'tax')),
  CONSTRAINT quotation_lines_quantity_positive CHECK (quantity >= 1),
  CONSTRAINT quotation_lines_money_nonnegative CHECK (unit_paise >= 0 AND amount_paise >= 0)
);

CREATE TRIGGER quotation_lines_immutable
BEFORE UPDATE OR DELETE ON quotation_lines
FOR EACH ROW EXECUTE FUNCTION reject_quotation_delete();

CREATE TABLE quotation_entitlements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  recipient_id uuid NOT NULL REFERENCES recipients (id) ON DELETE RESTRICT,
  band_id uuid REFERENCES budget_bands (id) ON DELETE RESTRICT,
  band_label text NOT NULL,
  amount_paise bigint NOT NULL,
  CONSTRAINT quotation_entitlements_unique UNIQUE (quotation_id, recipient_id),
  CONSTRAINT quotation_entitlements_amount_nonnegative CHECK (amount_paise >= 0)
);

COMMENT ON TABLE quotation_entitlements IS 'Frozen budget entitlement. Names, emails, phones and addresses are not copied.';

CREATE TRIGGER quotation_entitlements_immutable
BEFORE UPDATE OR DELETE ON quotation_entitlements
FOR EACH ROW EXECUTE FUNCTION reject_quotation_delete();

CREATE TABLE quotation_products (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  product_id uuid NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
  band_id uuid REFERENCES budget_bands (id) ON DELETE RESTRICT,
  name text NOT NULL,
  band_label text NOT NULL,
  campaign_price_paise bigint NOT NULL,
  in_stock boolean NOT NULL,
  CONSTRAINT quotation_products_unique UNIQUE (quotation_id, product_id),
  CONSTRAINT quotation_products_price_positive CHECK (campaign_price_paise > 0)
);

COMMENT ON TABLE quotation_products IS 'Frozen eligible gift prices. Procurement cost and vendor fields are not copied.';

CREATE TRIGGER quotation_products_immutable
BEFORE UPDATE OR DELETE ON quotation_products
FOR EACH ROW EXECUTE FUNCTION reject_quotation_delete();

CREATE TABLE campaign_billing (
  campaign_id uuid PRIMARY KEY REFERENCES campaigns (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  legal_name text NOT NULL DEFAULT '',
  line1 text NOT NULL DEFAULT '',
  city text NOT NULL DEFAULT '',
  state text NOT NULL DEFAULT '',
  pin text NOT NULL DEFAULT '',
  gstin text NOT NULL DEFAULT '',
  po_number text NOT NULL DEFAULT '',
  phone text NOT NULL DEFAULT '',
  email text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT campaign_billing_company_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE TABLE finance_capabilities (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  token_hash bytea NOT NULL,
  token_sealed bytea,
  scope text NOT NULL DEFAULT 'payment_only',
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT finance_capabilities_hash_unique UNIQUE (token_hash),
  CONSTRAINT finance_capabilities_scope CHECK (scope = 'payment_only'),
  CONSTRAINT finance_capabilities_hash_len CHECK (octet_length(token_hash) = 32)
);

CREATE INDEX finance_capabilities_quote_idx ON finance_capabilities (quotation_id, created_at DESC);

COMMENT ON TABLE finance_capabilities IS 'Payment-only access. The raw token is not stored. token_sealed is an encrypted copy for reprinting the current link.';

CREATE TABLE finance_idempotency (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  idempotency_key text NOT NULL,
  request_hash text NOT NULL,
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT finance_idempotency_unique UNIQUE (company_id, idempotency_key),
  CONSTRAINT finance_idempotency_key_len CHECK (char_length(idempotency_key) BETWEEN 8 AND 80),
  CONSTRAINT finance_idempotency_hash CHECK (request_hash ~ '^[0-9a-f]{64}$')
);

-- Phase 12 records provider attempts here. Phase 11 does not capture payments.
CREATE TABLE payment_operations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quotation_id uuid NOT NULL REFERENCES quotations (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  status text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT payment_operations_status_known CHECK (status IN ('pending', 'captured', 'failed', 'abandoned'))
);

CREATE INDEX payment_operations_quote_idx ON payment_operations (quotation_id, status);

INSERT INTO platform_settings (key, value) VALUES
  ('commercial_pricing', '{"profile":"unconfigured","version":1,"taxPolicy":"pending","rounding":"half_up","supplier":{"legalName":"","address":"","gstin":"","pan":""}}'::jsonb);
