-- +goose Up
-- The signup looks up a mailbox whatever the case of the address is.
CREATE INDEX IF NOT EXISTS newsletter_consents_mailbox ON newsletter_consents (site_id, lower(email));

-- +goose Down
DROP INDEX IF EXISTS newsletter_consents_mailbox;
