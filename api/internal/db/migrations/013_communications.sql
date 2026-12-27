-- Phase 15C: manual invitation and reminder tracking (no outbound automation).

CREATE TABLE recipient_communication_state (
  campaign_id uuid NOT NULL REFERENCES campaigns (id) ON DELETE CASCADE,
  recipient_id uuid NOT NULL REFERENCES recipients (id) ON DELETE CASCADE,
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  invitation_status text NOT NULL DEFAULT 'pending' CHECK (invitation_status IN ('pending', 'sent')),
  invitation_recorded_at timestamptz,
  invitation_operator_id uuid REFERENCES users (id) ON DELETE SET NULL,
  reminder_count integer NOT NULL DEFAULT 0 CHECK (reminder_count >= 0),
  last_reminder_recorded_at timestamptz,
  last_reminder_operator_id uuid REFERENCES users (id) ON DELETE SET NULL,
  PRIMARY KEY (campaign_id, recipient_id),
  CONSTRAINT recipient_communication_company_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE CASCADE,
  CONSTRAINT recipient_communication_recipient_fk FOREIGN KEY (recipient_id, company_id) REFERENCES recipients (id, company_id) ON DELETE CASCADE
);

CREATE TABLE communication_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id uuid NOT NULL REFERENCES campaigns (id) ON DELETE CASCADE,
  recipient_id uuid NOT NULL REFERENCES recipients (id) ON DELETE CASCADE,
  company_id uuid NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('invitation', 'reminder')),
  operator_id uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  recorded_at timestamptz NOT NULL DEFAULT now(),
  reminder_window_days integer CHECK (reminder_window_days IS NULL OR reminder_window_days IN (1, 3, 7)),
  idempotency_key text,
  CONSTRAINT communication_events_unique_key UNIQUE (idempotency_key)
);

CREATE INDEX communication_events_campaign_idx ON communication_events (campaign_id, kind, recorded_at DESC);
CREATE INDEX communication_events_recipient_idx ON communication_events (campaign_id, recipient_id, kind);

COMMENT ON TABLE recipient_communication_state IS 'Latest invitation and reminder counts recorded by Admin. Copying or opening WhatsApp does not update this table.';
COMMENT ON TABLE communication_events IS 'Append-only manual communication history with operator attribution.';