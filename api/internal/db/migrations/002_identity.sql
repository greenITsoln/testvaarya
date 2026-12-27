-- Identity, OTP challenges, admin factors, and session controls.
-- OTP rows store HMAC-SHA256 digests only. Plaintext codes are never stored.

ALTER TABLE users
  ADD COLUMN phone text NOT NULL DEFAULT '',
  ADD COLUMN designation text NOT NULL DEFAULT '',
  ADD COLUMN password_hash text;

ALTER TABLE companies
  ADD COLUMN website text NOT NULL DEFAULT '',
  ADD COLUMN company_size text NOT NULL DEFAULT '',
  ADD COLUMN phone text NOT NULL DEFAULT '';

ALTER TABLE sessions
  ADD COLUMN audience text NOT NULL DEFAULT 'company',
  ADD COLUMN csrf_hash text NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000',
  ADD COLUMN last_activity_at timestamptz NOT NULL DEFAULT now(),
  ADD COLUMN keep_signed_in boolean NOT NULL DEFAULT true,
  ADD COLUMN selection_open boolean NOT NULL DEFAULT false,
  ADD COLUMN fresh_otp_until timestamptz,
  ADD COLUMN campaign_ref text NOT NULL DEFAULT '';

ALTER TABLE sessions
  ADD CONSTRAINT sessions_audience_known CHECK (audience IN ('company', 'recipient', 'admin')),
  ADD CONSTRAINT sessions_csrf_hash_sha256 CHECK (csrf_hash ~ '^[0-9a-f]{64}$');

CREATE TABLE otp_challenges (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email_normalized text NOT NULL,
  purpose text NOT NULL,
  code_hash text NOT NULL,
  expires_at timestamptz NOT NULL,
  attempt_count integer NOT NULL DEFAULT 0,
  consumed_at timestamptz,
  superseded_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  client_ip text NOT NULL DEFAULT '',
  payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  CONSTRAINT otp_purpose_known CHECK (purpose IN ('register', 'company_login', 'recipient_login', 'sensitive')),
  CONSTRAINT otp_code_hash_sha256 CHECK (code_hash ~ '^[0-9a-f]{64}$'),
  CONSTRAINT otp_attempt_count_nonnegative CHECK (attempt_count >= 0),
  CONSTRAINT otp_payload_object CHECK (jsonb_typeof(payload) = 'object'),
  CONSTRAINT otp_expiry_after_create CHECK (expires_at > created_at)
);

CREATE INDEX otp_challenges_email_purpose_idx ON otp_challenges (email_normalized, purpose, created_at DESC);

CREATE TABLE auth_attempts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email_normalized text NOT NULL,
  client_ip text NOT NULL DEFAULT '',
  purpose text NOT NULL,
  result text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT auth_attempts_purpose_known CHECK (purpose IN ('register', 'company_login', 'recipient_login', 'sensitive', 'admin_login', 'admin_totp')),
  CONSTRAINT auth_attempts_result_known CHECK (result IN ('sent', 'suppressed', 'resend_wait', 'throttled'))
);

CREATE INDEX auth_attempts_email_idx ON auth_attempts (email_normalized, purpose, created_at DESC);
CREATE INDEX auth_attempts_ip_idx ON auth_attempts (client_ip, created_at DESC);

CREATE TABLE admin_factors (
  user_id uuid PRIMARY KEY REFERENCES users (id),
  totp_ciphertext bytea NOT NULL,
  totp_nonce bytea NOT NULL,
  last_step bigint,
  enrolled_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER admin_factors_set_updated_at
BEFORE UPDATE ON admin_factors
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE admin_challenges (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users (id),
  purpose text NOT NULL,
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT admin_challenges_purpose_known CHECK (purpose IN ('totp', 'reenroll')),
  CONSTRAINT admin_challenges_expiry_after_create CHECK (expires_at > created_at)
);

CREATE TABLE recovery_codes (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users (id),
  code_hash text NOT NULL,
  used_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT recovery_codes_hash_sha256 CHECK (code_hash ~ '^[0-9a-f]{64}$'),
  CONSTRAINT recovery_codes_hash_unique UNIQUE (code_hash)
);

CREATE INDEX recovery_codes_user_idx ON recovery_codes (user_id);

COMMENT ON COLUMN otp_challenges.code_hash IS 'HMAC-SHA256 of the one-time code. The plaintext code is never stored.';
COMMENT ON COLUMN admin_factors.totp_ciphertext IS 'AES-GCM ciphertext of the authenticator secret.';
COMMENT ON COLUMN recovery_codes.code_hash IS 'SHA-256 of a recovery code. The plaintext code is never stored.';
