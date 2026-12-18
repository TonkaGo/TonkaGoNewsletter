-- +goose Up
-- Campaigns can be scheduled and cancelled; the mirror object is linked
-- by id instead of by its path.
ALTER TABLE newsletter_campaigns
    ADD COLUMN IF NOT EXISTS scheduled_at timestamptz,
    ADD COLUMN IF NOT EXISTS mirror_object_id bigint REFERENCES objects(id) ON DELETE SET NULL;
ALTER TABLE newsletter_campaigns DROP CONSTRAINT IF EXISTS newsletter_campaigns_status_check;
ALTER TABLE newsletter_campaigns ADD CONSTRAINT newsletter_campaigns_status_check
    CHECK (status IN ('draft', 'scheduled', 'running', 'paused', 'completed', 'cancelled'));
ALTER TABLE newsletter_campaigns ADD CONSTRAINT newsletter_campaigns_schedule_check
    CHECK (status <> 'scheduled' OR scheduled_at IS NOT NULL);
CREATE INDEX IF NOT EXISTS newsletter_campaigns_due ON newsletter_campaigns (scheduled_at) WHERE status = 'scheduled';

UPDATE newsletter_campaigns AS campaign SET mirror_object_id = object.id
FROM objects AS object
WHERE object.path = '/newsletter-campaign-' || campaign.id AND campaign.mirror_object_id IS NULL;

ALTER TABLE newsletter_deliveries DROP CONSTRAINT IF EXISTS newsletter_deliveries_status_check;
ALTER TABLE newsletter_deliveries ADD CONSTRAINT newsletter_deliveries_status_check
    CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'unknown', 'skipped', 'cancelled'));
CREATE INDEX IF NOT EXISTS newsletter_delivery_attempts_started ON newsletter_delivery_attempts (started_at);

-- Sending speed (one row). hourly_limit NULL = the default from
-- TONKAGO_NEWSLETTER_HOURLY_LIMIT.
CREATE TABLE IF NOT EXISTS newsletter_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    hourly_limit integer CHECK (hourly_limit BETWEEN 1 AND 100000),
    daily_limit integer NOT NULL DEFAULT 0 CHECK (daily_limit BETWEEN 0 AND 10000000),
    window_from text NOT NULL DEFAULT '',
    window_to text NOT NULL DEFAULT '',
    weekdays_only boolean NOT NULL DEFAULT false,
    timezone text NOT NULL DEFAULT 'Europe/Zurich',
    failure_limit integer NOT NULL DEFAULT 3 CHECK (failure_limit BETWEEN 1 AND 1000),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO newsletter_settings (singleton) VALUES (true) ON CONFLICT DO NOTHING;

-- The mirror class knows the new states.
UPDATE object_classes SET definition = jsonb_set(definition, '{fields}', (
    SELECT jsonb_agg(CASE WHEN field->>'name' = 'status'
        THEN jsonb_set(field, '{options}', '["queued", "scheduled", "running", "paused", "completed", "cancelled", "error"]'::jsonb)
        ELSE field END ORDER BY position)
    FROM jsonb_array_elements(definition->'fields') WITH ORDINALITY AS entry(field, position)
))
WHERE key = 'newsletter_campaign' AND jsonb_typeof(definition->'fields') = 'array' AND definition->'fields' <> '[]'::jsonb;

-- +goose Down
DROP TABLE IF EXISTS newsletter_settings;
DROP INDEX IF EXISTS newsletter_delivery_attempts_started;
UPDATE newsletter_deliveries SET status = 'skipped' WHERE status = 'cancelled';
ALTER TABLE newsletter_deliveries DROP CONSTRAINT newsletter_deliveries_status_check;
ALTER TABLE newsletter_deliveries ADD CONSTRAINT newsletter_deliveries_status_check
    CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'unknown', 'skipped'));
DROP INDEX IF EXISTS newsletter_campaigns_due;
UPDATE newsletter_campaigns SET status = 'paused' WHERE status = 'scheduled';
UPDATE newsletter_campaigns SET status = 'completed' WHERE status = 'cancelled';
ALTER TABLE newsletter_campaigns DROP CONSTRAINT newsletter_campaigns_schedule_check;
ALTER TABLE newsletter_campaigns DROP CONSTRAINT newsletter_campaigns_status_check;
ALTER TABLE newsletter_campaigns ADD CONSTRAINT newsletter_campaigns_status_check
    CHECK (status IN ('draft', 'running', 'paused', 'completed'));
ALTER TABLE newsletter_campaigns DROP COLUMN mirror_object_id, DROP COLUMN scheduled_at;
