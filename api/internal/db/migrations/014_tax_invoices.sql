-- External tax invoice PDFs uploaded by Varyaa Admin after selection close.
-- Quotation references remain on quotations; these numbers are tax invoice references only.

CREATE TABLE tax_invoices (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  campaign_id uuid NOT NULL,
  invoice_number text NOT NULL,
  invoice_number_normalized text NOT NULL,
  invoice_date date NOT NULL,
  file_id uuid NOT NULL REFERENCES file_metadata (id) ON DELETE RESTRICT,
  uploaded_by uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  uploaded_at timestamptz NOT NULL DEFAULT now(),
  notes text NOT NULL DEFAULT '',
  CONSTRAINT tax_invoices_campaign_fk FOREIGN KEY (campaign_id, company_id) REFERENCES campaigns (id, company_id) ON DELETE RESTRICT,
  CONSTRAINT tax_invoices_number_nonempty CHECK (length(btrim(invoice_number)) > 0),
  CONSTRAINT tax_invoices_normalized_nonempty CHECK (length(btrim(invoice_number_normalized)) > 0),
  CONSTRAINT tax_invoices_file_unique UNIQUE (file_id),
  CONSTRAINT tax_invoices_normalized_unique UNIQUE (invoice_number_normalized)
);

CREATE INDEX tax_invoices_campaign_idx ON tax_invoices (campaign_id, invoice_date DESC, uploaded_at DESC);
CREATE INDEX tax_invoices_company_idx ON tax_invoices (company_id, uploaded_at DESC);

COMMENT ON TABLE tax_invoices IS 'Immutable external tax invoices. Normalized number uniqueness scope is platform-wide until Finance confirms otherwise.';

CREATE FUNCTION reject_tax_invoice_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'tax invoices are append-only';
END;
$$;

CREATE TRIGGER tax_invoices_immutable
BEFORE UPDATE OR DELETE ON tax_invoices
FOR EACH ROW EXECUTE FUNCTION reject_tax_invoice_mutation();

ALTER TABLE dashboard_alerts DROP CONSTRAINT dashboard_alerts_type_known;
ALTER TABLE dashboard_alerts ADD CONSTRAINT dashboard_alerts_type_known CHECK (event_type IN (
  'enquiry.created', 'campaign.submitted', 'payment.confirmed', 'issue.opened',
  'participation.corrected', 'participation.swapped', 'participation.added',
  'quotation.incremental', 'payment.exception', 'campaign.deadline_extended',
  'campaign.cancelled', 'campaign.closed', 'unused.calculated', 'settlement.recorded',
  'selection.confirmed', 'selection.stock_exception', 'selection.replaced',
  'selection.thank_you', 'selection.escalated',
  'order.status', 'order.delivery_failed', 'order.delivery_follow_up',
  'invoice.uploaded', 'invoice.ready'
));