-- Keep the CSRF token recoverable so a session read does not mint a replacement.
-- The hash remains the verifier. The sealed value is the same token encrypted with the server secret.

ALTER TABLE sessions
  ADD COLUMN csrf_sealed bytea;

COMMENT ON COLUMN sessions.csrf_sealed IS 'Encrypted CSRF token issued with the session. Session reads return this token instead of replacing it.';
