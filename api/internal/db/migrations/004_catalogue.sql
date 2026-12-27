-- Catalogue, platform settings, serviceable PINs, enquiries and dashboard alerts.
-- Money is bigint paise. Tax rates stay null until a client-approved value is stored.

CREATE TABLE budget_bands (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  label text NOT NULL,
  amount_paise bigint NOT NULL,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT budget_bands_label_nonempty CHECK (length(btrim(label)) > 0),
  CONSTRAINT budget_bands_amount_positive CHECK (amount_paise > 0)
);

CREATE UNIQUE INDEX budget_bands_one_active_amount ON budget_bands (amount_paise) WHERE active;

CREATE TRIGGER budget_bands_set_updated_at
BEFORE UPDATE ON budget_bands
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE catalogue_categories (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT catalogue_categories_name_unique UNIQUE (name)
);

CREATE TABLE occasions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  active boolean NOT NULL DEFAULT true,
  cutoff_on date,
  default_campaign_name text NOT NULL DEFAULT '',
  greeting text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT occasions_name_unique UNIQUE (name)
);

CREATE TRIGGER occasions_set_updated_at
BEFORE UPDATE ON occasions
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE suppliers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  CONSTRAINT suppliers_name_nonempty CHECK (length(btrim(name)) > 0)
);

CREATE TABLE products (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  sku text NOT NULL,
  slug text NOT NULL,
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  category_id uuid REFERENCES catalogue_categories (id),
  band_id uuid REFERENCES budget_bands (id),
  supplier_id uuid REFERENCES suppliers (id),
  vendor_sku text NOT NULL DEFAULT '',
  procurement_cost_paise bigint,
  campaign_price_paise bigint,
  gst_rate_bps integer,
  hsn text NOT NULL DEFAULT '',
  internal_notes text NOT NULL DEFAULT '',
  fulfilment text NOT NULL DEFAULT 'physical',
  bundle_contents text[] NOT NULL DEFAULT '{}',
  in_stock boolean NOT NULL DEFAULT true,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT products_sku_unique UNIQUE (sku),
  CONSTRAINT products_slug_unique UNIQUE (slug),
  CONSTRAINT products_name_nonempty CHECK (length(btrim(name)) > 0),
  CONSTRAINT products_fulfilment_known CHECK (fulfilment IN ('physical', 'digital')),
  CONSTRAINT products_cost_nonnegative CHECK (procurement_cost_paise IS NULL OR procurement_cost_paise >= 0),
  CONSTRAINT products_price_positive CHECK (campaign_price_paise IS NULL OR campaign_price_paise > 0),
  CONSTRAINT products_gst_range CHECK (gst_rate_bps IS NULL OR (gst_rate_bps >= 0 AND gst_rate_bps <= 10000))
);

CREATE INDEX products_list_idx ON products (active, updated_at DESC);
CREATE INDEX products_band_idx ON products (band_id);

CREATE TRIGGER products_set_updated_at
BEFORE UPDATE ON products
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE product_variants (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  product_id uuid NOT NULL REFERENCES products (id),
  option_name text NOT NULL,
  option_value text NOT NULL,
  CONSTRAINT product_variants_unique UNIQUE (product_id, option_name, option_value),
  CONSTRAINT product_variants_name_nonempty CHECK (length(btrim(option_name)) > 0 AND length(btrim(option_value)) > 0)
);

CREATE TABLE product_occasions (
  product_id uuid NOT NULL REFERENCES products (id),
  occasion_id uuid NOT NULL REFERENCES occasions (id),
  PRIMARY KEY (product_id, occasion_id)
);

CREATE TABLE product_images (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  product_id uuid NOT NULL REFERENCES products (id),
  storage_key text NOT NULL,
  content_type text NOT NULL,
  byte_size bigint NOT NULL,
  sort_order integer NOT NULL DEFAULT 0,
  is_primary boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT product_images_key_unique UNIQUE (storage_key),
  CONSTRAINT product_images_size_nonnegative CHECK (byte_size >= 0)
);

CREATE TABLE service_pins (
  pin text PRIMARY KEY,
  locality text NOT NULL,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT service_pins_format CHECK (pin ~ '^[0-9]{6}$'),
  CONSTRAINT service_pins_locality_nonempty CHECK (length(btrim(locality)) > 0)
);

CREATE TRIGGER service_pins_set_updated_at
BEFORE UPDATE ON service_pins
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE platform_settings (
  key text PRIMARY KEY,
  value jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT platform_settings_object CHECK (jsonb_typeof(value) = 'object')
);

INSERT INTO platform_settings (key, value) VALUES
  ('gst', '{"rateBps": null, "unusedAmountTreatment": "pending"}'::jsonb);

CREATE TABLE enquiries (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  work_email text NOT NULL,
  phone text NOT NULL,
  company text NOT NULL,
  employee_range text NOT NULL,
  interests jsonb NOT NULL,
  launch_timing text NOT NULL,
  city text NOT NULL DEFAULT '',
  budget_note text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'new',
  internal_notes text NOT NULL DEFAULT '',
  fingerprint text NOT NULL,
  client_ip text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT enquiries_status_known CHECK (status IN ('new', 'in_progress', 'closed')),
  CONSTRAINT enquiries_interests_array CHECK (jsonb_typeof(interests) = 'array')
);

CREATE INDEX enquiries_created_idx ON enquiries (created_at DESC);
CREATE INDEX enquiries_fingerprint_idx ON enquiries (fingerprint, created_at DESC);

CREATE TRIGGER enquiries_set_updated_at
BEFORE UPDATE ON enquiries
FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE dashboard_alerts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  event_type text NOT NULL,
  entity_type text NOT NULL,
  entity_id text NOT NULL,
  summary text NOT NULL,
  href text NOT NULL,
  audience text NOT NULL DEFAULT 'admin',
  company_id uuid REFERENCES companies (id),
  read_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT dashboard_alerts_once UNIQUE (event_type, entity_id),
  CONSTRAINT dashboard_alerts_type_known CHECK (event_type IN ('enquiry.created', 'campaign.submitted', 'payment.confirmed', 'issue.opened'))
);

CREATE INDEX dashboard_alerts_open_idx ON dashboard_alerts (audience, created_at DESC);
