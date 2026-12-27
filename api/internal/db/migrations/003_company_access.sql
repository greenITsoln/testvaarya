-- Company settings, offices, billing, branding, and pending memberships.
-- HR contact stays on the user row referenced by companies.hr_user_id.

ALTER TABLE memberships DROP CONSTRAINT memberships_status_known;
ALTER TABLE memberships
  ADD CONSTRAINT memberships_status_known CHECK (status IN ('active', 'pending', 'revoked'));

ALTER TABLE companies
  ADD COLUMN hr_user_id uuid REFERENCES users (id),
  ADD COLUMN greeting text NOT NULL DEFAULT '',
  ADD COLUMN logo_file_id uuid REFERENCES file_metadata (id),
  ADD COLUMN logo_revision integer NOT NULL DEFAULT 0,
  ADD COLUMN logo_placement_approved boolean NOT NULL DEFAULT false,
  ADD COLUMN billing_legal_name text NOT NULL DEFAULT '',
  ADD COLUMN billing_line1 text NOT NULL DEFAULT '',
  ADD COLUMN billing_city text NOT NULL DEFAULT '',
  ADD COLUMN billing_state text NOT NULL DEFAULT '',
  ADD COLUMN billing_pin text NOT NULL DEFAULT '',
  ADD COLUMN gstin text NOT NULL DEFAULT '',
  ADD COLUMN billing_phone text NOT NULL DEFAULT '',
  ADD COLUMN billing_email text NOT NULL DEFAULT '';

CREATE TABLE company_offices (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id),
  label text NOT NULL,
  line1 text NOT NULL,
  line2 text NOT NULL DEFAULT '',
  city text NOT NULL,
  state text NOT NULL,
  pin text NOT NULL,
  contact_name text NOT NULL DEFAULT '',
  contact_phone text NOT NULL DEFAULT '',
  is_default boolean NOT NULL DEFAULT false,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT company_offices_label_nonempty CHECK (length(btrim(label)) > 0),
  CONSTRAINT company_offices_line1_nonempty CHECK (length(btrim(line1)) > 0),
  CONSTRAINT company_offices_city_nonempty CHECK (length(btrim(city)) > 0),
  CONSTRAINT company_offices_state_nonempty CHECK (length(btrim(state)) > 0),
  CONSTRAINT company_offices_pin_digits CHECK (pin ~ '^[0-9]{6}$')
);

CREATE INDEX company_offices_company_idx ON company_offices (company_id) WHERE active;
CREATE UNIQUE INDEX company_offices_one_default ON company_offices (company_id) WHERE is_default AND active;

CREATE TRIGGER company_offices_set_updated_at
BEFORE UPDATE ON company_offices
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

COMMENT ON TABLE company_offices IS 'At most three active offices are enforced by the company service transaction, not only by this table.';
