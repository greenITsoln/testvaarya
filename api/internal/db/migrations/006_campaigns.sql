-- Campaign drafts, participants, budgets, gift-pool choices and logo approvals.
-- Drafts stay editable. Quotation, payment and launch snapshots are later phases.
-- Money stays on budget_bands as integer paise. This migration does not store a client total.

ALTER TABLE recipients
  ADD CONSTRAINT recipients_id_company_key UNIQUE (id, company_id);

ALTER TABLE company_offices
  ADD CONSTRAINT company_offices_id_company_key UNIQUE (id, company_id);

ALTER TABLE file_metadata
  ADD CONSTRAINT file_metadata_id_company_key UNIQUE (id, company_id);

CREATE TABLE campaign_reference_counters (
  business_year integer PRIMARY KEY,
  last_number integer NOT NULL,
  CONSTRAINT campaign_reference_counters_year CHECK (business_year >= 2000),
  CONSTRAINT campaign_reference_counters_number CHECK (last_number >= 0)
);

COMMENT ON TABLE campaign_reference_counters IS 'Per business-year sequence for VRY-YYYY-NNN. Never derive the next value by counting campaigns.';

CREATE TABLE campaigns (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  public_ref text NOT NULL,
  name text NOT NULL,
  occasion_id uuid NOT NULL REFERENCES occasions (id) ON DELETE RESTRICT,
  audience text NOT NULL DEFAULT 'employees',
  audience_description text NOT NULL DEFAULT '',
  delivery_mode text NOT NULL DEFAULT 'individual',
  office_id uuid,
  deadline_policy text NOT NULL DEFAULT 'default_after_payment',
  explicit_deadline date,
  branding_source text NOT NULL DEFAULT 'company',
  logo_file_id uuid,
  logo_revision integer NOT NULL DEFAULT 0,
  greeting text NOT NULL DEFAULT '',
  unclaimed_preference text NOT NULL DEFAULT 'voucher',
  current_step text NOT NULL DEFAULT 'details',
  force_branding boolean NOT NULL DEFAULT false,
  exclude_imported_defaults boolean NOT NULL DEFAULT false,
  budget_mode text NOT NULL DEFAULT 'uniform',
  default_band_id uuid REFERENCES budget_bands (id) ON DELETE RESTRICT,
  status text NOT NULL DEFAULT 'draft',
  version integer NOT NULL DEFAULT 1,
  idempotency_key text,
  created_by uuid REFERENCES users (id) ON DELETE RESTRICT,
  updated_by uuid REFERENCES users (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT campaigns_public_ref_unique UNIQUE (public_ref),
  CONSTRAINT campaigns_name_len CHECK (char_length(btrim(name)) BETWEEN 1 AND 140),
  CONSTRAINT campaigns_audience_known CHECK (audience IN ('employees', 'customers', 'others')),
  CONSTRAINT campaigns_others_detail CHECK (audience <> 'others' OR char_length(btrim(audience_description)) BETWEEN 1 AND 160),
  CONSTRAINT campaigns_description_len CHECK (char_length(audience_description) <= 160),
  CONSTRAINT campaigns_delivery_known CHECK (delivery_mode IN ('individual', 'office')),
  CONSTRAINT campaigns_office_required CHECK (delivery_mode <> 'office' OR office_id IS NOT NULL),
  CONSTRAINT campaigns_deadline_known CHECK (deadline_policy IN ('default_after_payment', 'explicit')),
  CONSTRAINT campaigns_explicit_deadline CHECK (deadline_policy <> 'explicit' OR explicit_deadline IS NOT NULL),
  CONSTRAINT campaigns_branding_known CHECK (branding_source IN ('company', 'campaign')),
  CONSTRAINT campaigns_unclaimed_known CHECK (unclaimed_preference IN ('voucher', 'refund')),
  CONSTRAINT campaigns_step_known CHECK (current_step IN ('details', 'branding', 'recipients', 'gifts', 'billing', 'payment')),
  CONSTRAINT campaigns_budget_mode_known CHECK (budget_mode IN ('uniform', 'group')),
  CONSTRAINT campaigns_status_known CHECK (status IN ('draft', 'awaiting_payment', 'live', 'closed')),
  CONSTRAINT campaigns_version_positive CHECK (version >= 1),
  CONSTRAINT campaigns_logo_revision_nonnegative CHECK (logo_revision >= 0),
  CONSTRAINT campaigns_idempotency_len CHECK (idempotency_key IS NULL OR char_length(idempotency_key) BETWEEN 8 AND 80),
  CONSTRAINT campaigns_office_company_fk FOREIGN KEY (office_id, company_id) REFERENCES company_offices (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT campaigns_logo_company_fk FOREIGN KEY (logo_file_id, company_id) REFERENCES file_metadata (id, company_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX campaigns_idempotency_idx ON campaigns (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX campaigns_company_updated_idx ON campaigns (company_id, updated_at DESC);
CREATE INDEX campaigns_company_status_idx ON campaigns (company_id, status);
CREATE INDEX campaigns_company_occasion_idx ON campaigns (company_id, occasion_id);
CREATE INDEX campaigns_company_created_idx ON campaigns (company_id, created_at DESC);

CREATE TRIGGER campaigns_set_updated_at
BEFORE UPDATE ON campaigns
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE campaigns
  ADD CONSTRAINT campaigns_id_company_key UNIQUE (id, company_id);

CREATE TABLE campaign_group_budgets (
  campaign_id uuid NOT NULL REFERENCES campaigns (id) ON DELETE RESTRICT,
  company_id uuid NOT NULL,
  budget_group text NOT NULL,
  group_normalized text NOT NULL,
  band_id uuid NOT NULL REFERENCES budget_bands (id) ON DELETE RESTRICT,
  PRIMARY KEY (campaign_id, group_normalized),
  CONSTRAINT campaign_group_budgets_group_len CHECK (char_length(btrim(budget_group)) BETWEEN 1 AND 80),
  CONSTRAINT campaign_group_budgets_company_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE INDEX campaign_group_budgets_band_idx ON campaign_group_budgets (band_id);

CREATE TABLE campaign_participants (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  recipient_id uuid NOT NULL,
  override_band_id uuid REFERENCES budget_bands (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT campaign_participants_unique UNIQUE (campaign_id, recipient_id),
  CONSTRAINT campaign_participants_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT campaign_participants_recipient_fk FOREIGN KEY (recipient_id, company_id) REFERENCES recipients (id, company_id) ON DELETE RESTRICT
);

CREATE INDEX campaign_participants_company_idx ON campaign_participants (company_id, recipient_id);

CREATE TABLE campaign_gift_exclusions (
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  product_id uuid NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
  PRIMARY KEY (campaign_id, product_id),
  CONSTRAINT campaign_gift_exclusions_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE TABLE logo_placement_approvals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id uuid NOT NULL,
  company_id uuid NOT NULL,
  approved_by uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  logo_file_id uuid NOT NULL,
  logo_revision integer NOT NULL,
  template_version text NOT NULL,
  reusable boolean NOT NULL DEFAULT false,
  approved_at timestamptz NOT NULL DEFAULT now(),
  superseded_at timestamptz,
  CONSTRAINT logo_placement_approvals_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT logo_placement_approvals_file_fk FOREIGN KEY (logo_file_id, company_id) REFERENCES file_metadata (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT logo_placement_approvals_revision CHECK (logo_revision >= 0),
  CONSTRAINT logo_placement_approvals_template CHECK (char_length(btrim(template_version)) BETWEEN 1 AND 40)
);

CREATE INDEX logo_placement_approvals_match_idx
  ON logo_placement_approvals (company_id, logo_file_id, logo_revision)
  WHERE superseded_at IS NULL;

COMMENT ON TABLE campaigns IS 'Company campaign drafts. Status stays draft until a later phase submits a quotation. References are allocated from campaign_reference_counters in Asia/Kolkata years.';
COMMENT ON COLUMN campaigns.exclude_imported_defaults IS 'When true, imported recipient budget bands are not inherited. Master recipient rows are not changed.';
COMMENT ON COLUMN campaigns.unclaimed_preference IS 'Working preference for a later phase. voucher is the signed baseline. refund is manual. No voucher purchase or refund is performed here.';
