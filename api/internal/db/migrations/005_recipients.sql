-- Company recipient directory and temporary employee-import batches.
-- Employee-confirmed private delivery addresses are not stored here.
-- A later phase must keep those addresses out of this table, HR exports and API responses.

CREATE TABLE recipients (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  employee_id text,
  internal_ref text NOT NULL,
  name text NOT NULL,
  email text NOT NULL,
  email_normalized text NOT NULL,
  phone text NOT NULL,
  budget_group text NOT NULL,
  budget_group_normalized text NOT NULL,
  department text NOT NULL DEFAULT '',
  active boolean NOT NULL DEFAULT true,
  band_id uuid REFERENCES budget_bands (id) ON DELETE RESTRICT,
  address_line_1 text NOT NULL DEFAULT '',
  address_line_2 text NOT NULL DEFAULT '',
  city text NOT NULL DEFAULT '',
  state text NOT NULL DEFAULT '',
  pin text NOT NULL DEFAULT '',
  linked_user_id uuid REFERENCES users (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT recipients_name_len CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
  CONSTRAINT recipients_email_len CHECK (char_length(email_normalized) BETWEEN 3 AND 254),
  CONSTRAINT recipients_phone_len CHECK (char_length(btrim(phone)) BETWEEN 1 AND 32),
  CONSTRAINT recipients_group_len CHECK (char_length(btrim(budget_group)) BETWEEN 1 AND 80),
  CONSTRAINT recipients_department_len CHECK (char_length(department) <= 80),
  CONSTRAINT recipients_employee_len CHECK (employee_id IS NULL OR (char_length(btrim(employee_id)) BETWEEN 1 AND 64)),
  CONSTRAINT recipients_ref_len CHECK (char_length(btrim(internal_ref)) BETWEEN 2 AND 40),
  CONSTRAINT recipients_address_len CHECK (
    char_length(address_line_1) <= 120
    AND char_length(address_line_2) <= 120
    AND char_length(city) <= 80
    AND char_length(state) <= 80
    AND char_length(pin) <= 6
  )
);

CREATE UNIQUE INDEX recipients_company_email_idx ON recipients (company_id, email_normalized);
CREATE UNIQUE INDEX recipients_company_employee_idx ON recipients (company_id, lower(employee_id)) WHERE employee_id IS NOT NULL;
CREATE UNIQUE INDEX recipients_company_ref_idx ON recipients (company_id, internal_ref);
CREATE UNIQUE INDEX recipients_company_linked_user_idx ON recipients (company_id, linked_user_id) WHERE linked_user_id IS NOT NULL;
CREATE INDEX recipients_company_active_idx ON recipients (company_id, active);
CREATE INDEX recipients_company_group_idx ON recipients (company_id, budget_group_normalized);
CREATE INDEX recipients_company_department_idx ON recipients (company_id, lower(department));
CREATE INDEX recipients_company_band_idx ON recipients (company_id, band_id);
CREATE INDEX recipients_company_name_idx ON recipients (company_id, lower(name));

CREATE TRIGGER recipients_set_updated_at
BEFORE UPDATE ON recipients
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE recipient_import_batches (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
  created_by uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  filename text NOT NULL,
  status text NOT NULL DEFAULT 'preview',
  expires_at timestamptz NOT NULL,
  total_rows integer NOT NULL,
  valid_count integer NOT NULL,
  invalid_count integer NOT NULL,
  duplicate_count integer NOT NULL,
  ignored_count integer NOT NULL,
  result jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  confirmed_at timestamptz,
  CONSTRAINT recipient_import_batches_identity UNIQUE (id, company_id),
  CONSTRAINT recipient_import_batches_status CHECK (status IN ('preview', 'confirmed', 'cancelled', 'expired')),
  CONSTRAINT recipient_import_batches_counts CHECK (
    total_rows = valid_count + invalid_count + duplicate_count + ignored_count
    AND valid_count >= 0 AND invalid_count >= 0 AND duplicate_count >= 0 AND ignored_count >= 0
  )
);

CREATE INDEX recipient_import_batches_company_idx ON recipient_import_batches (company_id, status, expires_at);

CREATE TABLE recipient_import_rows (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  batch_id uuid NOT NULL,
  company_id uuid NOT NULL,
  source_row integer NOT NULL,
  status text NOT NULL,
  payload jsonb NOT NULL,
  CONSTRAINT recipient_import_rows_status CHECK (status IN ('valid', 'invalid', 'duplicate', 'ignored')),
  CONSTRAINT recipient_import_rows_source_unique UNIQUE (batch_id, source_row),
  CONSTRAINT recipient_import_rows_batch_fk FOREIGN KEY (batch_id, company_id)
    REFERENCES recipient_import_batches (id, company_id) ON DELETE RESTRICT
);

CREATE INDEX recipient_import_rows_batch_idx ON recipient_import_rows (batch_id, source_row);
