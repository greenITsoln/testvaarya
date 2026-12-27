-- Help and support issues for HR, recipients and public login help.

CREATE TABLE support_reference_counters (
  business_year integer PRIMARY KEY,
  last_number integer NOT NULL,
  CONSTRAINT support_reference_counters_year CHECK (business_year >= 2000),
  CONSTRAINT support_reference_counters_number CHECK (last_number >= 0)
);

COMMENT ON TABLE support_reference_counters IS 'Per Asia/Kolkata year sequence for SUP-YYYY-NNN. Never derive the next value by counting issues.';

CREATE TABLE support_issues (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  reference text NOT NULL,
  category text NOT NULL,
  message text NOT NULL,
  status text NOT NULL DEFAULT 'open',
  source text NOT NULL,
  company_id uuid REFERENCES companies (id) ON DELETE RESTRICT,
  campaign_id uuid,
  order_id uuid REFERENCES gift_orders (id) ON DELETE RESTRICT,
  recipient_id uuid REFERENCES recipients (id) ON DELETE RESTRICT,
  submitted_by uuid REFERENCES users (id) ON DELETE SET NULL,
  contact_name text NOT NULL DEFAULT '',
  contact_email text NOT NULL DEFAULT '',
  contact_phone text NOT NULL DEFAULT '',
  client_ip inet,
  fingerprint text,
  order_delivered_at timestamptz,
  context jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz,
  CONSTRAINT support_issues_reference_unique UNIQUE (reference),
  CONSTRAINT support_issues_reference_len CHECK (char_length(reference) BETWEEN 8 AND 20),
  CONSTRAINT support_issues_category_known CHECK (category IN (
    'damaged_gift', 'wrong_gift', 'missing_item', 'delivery_problem', 'cannot_log_in', 'other'
  )),
  CONSTRAINT support_issues_status_known CHECK (status IN ('open', 'in_progress', 'resolved')),
  CONSTRAINT support_issues_source_known CHECK (source IN ('hr', 'recipient', 'public')),
  CONSTRAINT support_issues_message_nonempty CHECK (length(btrim(message)) > 0),
  CONSTRAINT support_issues_campaign_company_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT
);

CREATE INDEX support_issues_company_idx ON support_issues (company_id, status, created_at DESC);
CREATE INDEX support_issues_recipient_idx ON support_issues (recipient_id, created_at DESC);
CREATE INDEX support_issues_status_idx ON support_issues (status, created_at DESC);
CREATE INDEX support_issues_public_ip_idx ON support_issues (client_ip, created_at DESC) WHERE source = 'public';

CREATE TRIGGER support_issues_set_updated_at
BEFORE UPDATE ON support_issues
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE support_issue_attachments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  issue_id uuid NOT NULL REFERENCES support_issues (id) ON DELETE RESTRICT,
  storage_key text NOT NULL,
  content_type text NOT NULL,
  byte_size bigint NOT NULL,
  sha256 text NOT NULL,
  sort_order integer NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT support_issue_attachments_key_unique UNIQUE (storage_key),
  CONSTRAINT support_issue_attachments_key_len CHECK (char_length(storage_key) = 64),
  CONSTRAINT support_issue_attachments_byte_size_positive CHECK (byte_size > 0),
  CONSTRAINT support_issue_attachments_sha256_hex CHECK (sha256 ~ '^[0-9a-f]{64}$')
);

CREATE INDEX support_issue_attachments_issue_idx ON support_issue_attachments (issue_id, sort_order);

CREATE TABLE support_issue_notes (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  issue_id uuid NOT NULL REFERENCES support_issues (id) ON DELETE RESTRICT,
  admin_user_id uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  body text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT support_issue_notes_body_nonempty CHECK (length(btrim(body)) > 0)
);

CREATE INDEX support_issue_notes_issue_idx ON support_issue_notes (issue_id, created_at DESC);