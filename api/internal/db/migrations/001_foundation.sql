-- Varyaa foundation. Stored timestamps are timestamptz in UTC.
-- Business-facing presentation uses Asia/Kolkata.
-- Future monetary columns are bigint counts of paise. Do not store money as floating point.

CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END;
$$;

CREATE FUNCTION reject_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'this row cannot be updated or deleted';
END;
$$;

CREATE FUNCTION reject_outbox_rewrite() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.id IS DISTINCT FROM OLD.id
     OR NEW.company_id IS DISTINCT FROM OLD.company_id
     OR NEW.event_type IS DISTINCT FROM OLD.event_type
     OR NEW.payload IS DISTINCT FROM OLD.payload
     OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
    RAISE EXCEPTION 'outbox events are immutable';
  END IF;
  RETURN NEW;
END;
$$;

CREATE TABLE schema_migrations (
  version integer PRIMARY KEY,
  name text NOT NULL,
  checksum text NOT NULL,
  applied_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT schema_migrations_name_nonempty CHECK (length(btrim(name)) > 0),
  CONSTRAINT schema_migrations_checksum_sha256 CHECK (checksum ~ '^[0-9a-f]{64}$')
);

CREATE TRIGGER schema_migrations_append_only
BEFORE UPDATE OR DELETE ON schema_migrations
FOR EACH ROW EXECUTE FUNCTION reject_mutation();

CREATE TABLE users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email text NOT NULL,
  email_normalized text GENERATED ALWAYS AS (lower(btrim(email))) STORED,
  display_name text NOT NULL,
  platform_role text NOT NULL DEFAULT 'none',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT users_email_shape CHECK (position('@' IN email_normalized) > 1),
  CONSTRAINT users_display_name_nonempty CHECK (length(btrim(display_name)) > 0),
  CONSTRAINT users_platform_role_known CHECK (platform_role IN ('none', 'platform_admin')),
  CONSTRAINT users_email_normalized_unique UNIQUE (email_normalized)
);

CREATE TRIGGER users_set_updated_at
BEFORE UPDATE ON users
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE companies (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  legal_name text NOT NULL,
  display_name text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  presentation_timezone text NOT NULL DEFAULT 'Asia/Kolkata',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT companies_legal_name_nonempty CHECK (length(btrim(legal_name)) > 0),
  CONSTRAINT companies_display_name_nonempty CHECK (length(btrim(display_name)) > 0),
  CONSTRAINT companies_status_known CHECK (status IN ('active', 'suspended')),
  CONSTRAINT companies_timezone_nonempty CHECK (length(btrim(presentation_timezone)) > 0)
);

CREATE TRIGGER companies_set_updated_at
BEFORE UPDATE ON companies
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE memberships (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id),
  user_id uuid NOT NULL REFERENCES users (id),
  role text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT memberships_role_known CHECK (role IN ('owner', 'hr_manager', 'viewer', 'finance_payer', 'recipient')),
  CONSTRAINT memberships_status_known CHECK (status IN ('active', 'revoked')),
  CONSTRAINT memberships_company_user_unique UNIQUE (company_id, user_id)
);

CREATE INDEX memberships_user_id_idx ON memberships (user_id);

CREATE TRIGGER memberships_set_updated_at
BEFORE UPDATE ON memberships
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sessions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users (id),
  token_hash text NOT NULL,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sessions_token_hash_unique UNIQUE (token_hash),
  CONSTRAINT sessions_token_hash_sha256 CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  CONSTRAINT sessions_expiry_after_create CHECK (expires_at > created_at)
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);

CREATE TABLE consents (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users (id),
  company_id uuid REFERENCES companies (id),
  consent_type text NOT NULL,
  document_version text NOT NULL,
  accepted_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT consents_type_nonempty CHECK (length(btrim(consent_type)) > 0),
  CONSTRAINT consents_version_nonempty CHECK (length(btrim(document_version)) > 0),
  CONSTRAINT consents_once_per_version UNIQUE NULLS NOT DISTINCT (user_id, company_id, consent_type, document_version)
);

CREATE TABLE audit_log (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  occurred_at timestamptz NOT NULL DEFAULT now(),
  actor_user_id uuid REFERENCES users (id),
  company_id uuid REFERENCES companies (id),
  action text NOT NULL,
  entity_type text NOT NULL,
  entity_id text NOT NULL,
  request_id text NOT NULL,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  CONSTRAINT audit_action_nonempty CHECK (length(btrim(action)) > 0),
  CONSTRAINT audit_entity_type_nonempty CHECK (length(btrim(entity_type)) > 0),
  CONSTRAINT audit_entity_id_nonempty CHECK (length(btrim(entity_id)) > 0),
  CONSTRAINT audit_request_id_nonempty CHECK (length(btrim(request_id)) > 0),
  CONSTRAINT audit_metadata_object CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX audit_log_company_occurred_idx ON audit_log (company_id, occurred_at);
CREATE INDEX audit_log_entity_idx ON audit_log (entity_type, entity_id);

CREATE TRIGGER audit_log_append_only
BEFORE UPDATE OR DELETE ON audit_log
FOR EACH ROW EXECUTE FUNCTION reject_mutation();

CREATE TABLE file_metadata (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL REFERENCES companies (id),
  storage_key text NOT NULL,
  content_type text NOT NULL,
  byte_size bigint NOT NULL,
  sha256 text NOT NULL,
  created_by uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz,
  CONSTRAINT file_metadata_storage_key_unique UNIQUE (storage_key),
  CONSTRAINT file_metadata_storage_key_nonempty CHECK (length(btrim(storage_key)) > 0),
  CONSTRAINT file_metadata_content_type_nonempty CHECK (length(btrim(content_type)) > 0),
  CONSTRAINT file_metadata_byte_size_nonnegative CHECK (byte_size >= 0),
  CONSTRAINT file_metadata_sha256_hex CHECK (sha256 ~ '^[0-9a-f]{64}$')
);

CREATE INDEX file_metadata_company_idx ON file_metadata (company_id);

CREATE TABLE outbox (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid REFERENCES companies (id),
  event_type text NOT NULL,
  payload jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz,
  CONSTRAINT outbox_event_type_nonempty CHECK (length(btrim(event_type)) > 0),
  CONSTRAINT outbox_payload_object CHECK (jsonb_typeof(payload) = 'object')
);

CREATE INDEX outbox_unpublished_idx ON outbox (created_at) WHERE published_at IS NULL;

CREATE TRIGGER outbox_immutable
BEFORE UPDATE ON outbox
FOR EACH ROW EXECUTE FUNCTION reject_outbox_rewrite();

CREATE TRIGGER outbox_no_delete
BEFORE DELETE ON outbox
FOR EACH ROW EXECUTE FUNCTION reject_mutation();

COMMENT ON SCHEMA public IS 'Timestamps are timestamptz UTC. Future money columns are bigint paise. Business presentation uses Asia/Kolkata.';
