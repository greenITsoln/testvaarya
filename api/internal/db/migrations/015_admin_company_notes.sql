-- Admin-only operational notes on a company record (never shown to HR).

ALTER TABLE companies
  ADD COLUMN admin_notes text NOT NULL DEFAULT '';

COMMENT ON COLUMN companies.admin_notes IS 'Internal Admin notes for operational overview. Not exposed on HR routes.';