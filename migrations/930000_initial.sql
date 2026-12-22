-- +goose Up
-- Older Core installations already have the complete schema.
-- +goose StatementBegin
DO $$
BEGIN
IF to_regclass('newsletter_campaigns') IS NULL THEN
CREATE TABLE newsletter_campaigns (
    id bigint NOT NULL,
    site_id bigint NOT NULL,
    document_id bigint,
    created_by bigint,
    status text NOT NULL,
    pause_reason text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT newsletter_campaigns_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'running'::text, 'paused'::text, 'completed'::text])))
);

ALTER TABLE newsletter_campaigns ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME newsletter_campaigns_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE newsletter_consent_events (
    id bigint NOT NULL,
    consent_id bigint NOT NULL,
    event text NOT NULL,
    consent_text text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT newsletter_consent_events_event_check CHECK ((event = ANY (ARRAY['requested'::text, 'confirmed'::text, 'unsubscribed'::text])))
);

ALTER TABLE newsletter_consent_events ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME newsletter_consent_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE newsletter_consents (
    id bigint NOT NULL,
    site_id bigint NOT NULL,
    email text NOT NULL,
    status text NOT NULL,
    consent_text text NOT NULL,
    confirmation_digest bytea,
    confirmation_expires_at timestamp with time zone,
    confirmed_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT newsletter_consents_check CHECK ((((status = 'pending'::text) AND (confirmation_digest IS NOT NULL) AND (octet_length(confirmation_digest) = 32) AND (confirmation_expires_at IS NOT NULL)) OR ((status <> 'pending'::text) AND (confirmation_digest IS NULL) AND (confirmation_expires_at IS NULL)))),
    CONSTRAINT newsletter_consents_check1 CHECK (((status <> 'confirmed'::text) OR (confirmed_at IS NOT NULL))),
    CONSTRAINT newsletter_consents_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'confirmed'::text, 'unsubscribed'::text])))
);

ALTER TABLE newsletter_consents ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME newsletter_consents_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE newsletter_deliveries (
    id bigint NOT NULL,
    campaign_id bigint NOT NULL,
    consent_id bigint NOT NULL,
    object_id bigint,
    recipient text NOT NULL,
    sender text NOT NULL,
    reply_to text[] NOT NULL,
    subject text NOT NULL,
    html_body text NOT NULL,
    unsubscribe_placeholder text NOT NULL,
    status text NOT NULL,
    attempt_token bytea,
    lease_expires_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT newsletter_deliveries_check CHECK (((length(unsubscribe_placeholder) = 43) AND (POSITION((unsubscribe_placeholder) IN (html_body)) > 0))),
    CONSTRAINT newsletter_deliveries_check1 CHECK ((((status = 'sending'::text) AND (attempt_token IS NOT NULL) AND (octet_length(attempt_token) = 32) AND (lease_expires_at IS NOT NULL)) OR ((status <> 'sending'::text) AND (attempt_token IS NULL) AND (lease_expires_at IS NULL)))),
    CONSTRAINT newsletter_deliveries_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'sending'::text, 'sent'::text, 'failed'::text, 'unknown'::text, 'skipped'::text])))
);

ALTER TABLE newsletter_deliveries ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME newsletter_deliveries_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE newsletter_delivery_attempts (
    id bigint NOT NULL,
    delivery_id bigint NOT NULL,
    token bytea NOT NULL,
    status text NOT NULL,
    email_log_id bigint,
    error text DEFAULT ''::text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT newsletter_delivery_attempts_check CHECK ((((status = 'sending'::text) AND (completed_at IS NULL)) OR ((status <> 'sending'::text) AND (completed_at IS NOT NULL)))),
    CONSTRAINT newsletter_delivery_attempts_status_check CHECK ((status = ANY (ARRAY['sending'::text, 'sent'::text, 'failed'::text, 'unknown'::text, 'skipped'::text]))),
    CONSTRAINT newsletter_delivery_attempts_token_check CHECK ((octet_length(token) = 32))
);

ALTER TABLE newsletter_delivery_attempts ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME newsletter_delivery_attempts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE newsletter_throttle (
    singleton boolean DEFAULT true NOT NULL,
    next_send_at timestamp with time zone DEFAULT '-infinity'::timestamp with time zone NOT NULL,
    CONSTRAINT newsletter_throttle_singleton_check CHECK (singleton)
);

CREATE TABLE newsletter_unsubscribe_tokens (
    digest bytea NOT NULL,
    consent_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT newsletter_unsubscribe_tokens_digest_check CHECK ((octet_length(digest) = 32))
);

ALTER TABLE ONLY newsletter_campaigns
    ADD CONSTRAINT newsletter_campaigns_pkey PRIMARY KEY (id);

ALTER TABLE ONLY newsletter_consent_events
    ADD CONSTRAINT newsletter_consent_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY newsletter_consents
    ADD CONSTRAINT newsletter_consents_confirmation_digest_key UNIQUE (confirmation_digest);

ALTER TABLE ONLY newsletter_consents
    ADD CONSTRAINT newsletter_consents_pkey PRIMARY KEY (id);

ALTER TABLE ONLY newsletter_consents
    ADD CONSTRAINT newsletter_consents_site_id_email_key UNIQUE (site_id, email);

ALTER TABLE ONLY newsletter_deliveries
    ADD CONSTRAINT newsletter_deliveries_campaign_id_consent_id_key UNIQUE (campaign_id, consent_id);

ALTER TABLE ONLY newsletter_deliveries
    ADD CONSTRAINT newsletter_deliveries_pkey PRIMARY KEY (id);

ALTER TABLE ONLY newsletter_delivery_attempts
    ADD CONSTRAINT newsletter_delivery_attempts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY newsletter_delivery_attempts
    ADD CONSTRAINT newsletter_delivery_attempts_token_key UNIQUE (token);

ALTER TABLE ONLY newsletter_throttle
    ADD CONSTRAINT newsletter_throttle_pkey PRIMARY KEY (singleton);

ALTER TABLE ONLY newsletter_unsubscribe_tokens
    ADD CONSTRAINT newsletter_unsubscribe_tokens_pkey PRIMARY KEY (digest);

CREATE INDEX newsletter_consent_events_consent_id ON newsletter_consent_events USING btree (consent_id);

CREATE INDEX newsletter_deliveries_lease ON newsletter_deliveries USING btree (lease_expires_at) WHERE (status = 'sending'::text);

CREATE INDEX newsletter_deliveries_pending ON newsletter_deliveries USING btree (campaign_id, id) WHERE (status = 'pending'::text);

CREATE INDEX newsletter_delivery_attempts_delivery ON newsletter_delivery_attempts USING btree (delivery_id, id);

CREATE UNIQUE INDEX newsletter_delivery_attempts_one_sending ON newsletter_delivery_attempts USING btree (delivery_id) WHERE (status = 'sending'::text);

CREATE INDEX newsletter_unsubscribe_tokens_consent_id ON newsletter_unsubscribe_tokens USING btree (consent_id);

ALTER TABLE ONLY newsletter_campaigns
    ADD CONSTRAINT newsletter_campaigns_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY newsletter_campaigns
    ADD CONSTRAINT newsletter_campaigns_document_id_fkey FOREIGN KEY (document_id) REFERENCES public.documents(id) ON DELETE SET NULL;

ALTER TABLE ONLY newsletter_campaigns
    ADD CONSTRAINT newsletter_campaigns_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.sites(id) ON DELETE CASCADE;

ALTER TABLE ONLY newsletter_consent_events
    ADD CONSTRAINT newsletter_consent_events_consent_id_fkey FOREIGN KEY (consent_id) REFERENCES newsletter_consents(id) ON DELETE CASCADE;

ALTER TABLE ONLY newsletter_consents
    ADD CONSTRAINT newsletter_consents_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.sites(id) ON DELETE CASCADE;

ALTER TABLE ONLY newsletter_deliveries
    ADD CONSTRAINT newsletter_deliveries_campaign_id_fkey FOREIGN KEY (campaign_id) REFERENCES newsletter_campaigns(id) ON DELETE CASCADE;

ALTER TABLE ONLY newsletter_deliveries
    ADD CONSTRAINT newsletter_deliveries_consent_id_fkey FOREIGN KEY (consent_id) REFERENCES newsletter_consents(id) ON DELETE CASCADE;

ALTER TABLE ONLY newsletter_deliveries
    ADD CONSTRAINT newsletter_deliveries_object_id_fkey FOREIGN KEY (object_id) REFERENCES public.objects(id) ON DELETE SET NULL;

ALTER TABLE ONLY newsletter_delivery_attempts
    ADD CONSTRAINT newsletter_delivery_attempts_delivery_id_fkey FOREIGN KEY (delivery_id) REFERENCES newsletter_deliveries(id) ON DELETE CASCADE;

ALTER TABLE ONLY newsletter_delivery_attempts
    ADD CONSTRAINT newsletter_delivery_attempts_email_log_id_fkey FOREIGN KEY (email_log_id) REFERENCES public.email_log(id) ON DELETE SET NULL;

ALTER TABLE ONLY newsletter_unsubscribe_tokens
    ADD CONSTRAINT newsletter_unsubscribe_tokens_consent_id_fkey FOREIGN KEY (consent_id) REFERENCES newsletter_consents(id) ON DELETE CASCADE;

INSERT INTO newsletter_throttle (singleton) VALUES (true);
END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.object_classes (name, definition, key, group_name)
SELECT 'NewsletterCampaign', '{
  "name": "NewsletterCampaign",
  "fields": [
    {"name": "campaign_id", "type": "number", "required": true, "title": "Kampagne-ID"},
    {"name": "status", "type": "select", "required": true, "options": ["queued", "running", "paused", "completed", "error"], "title": "Status"},
    {"name": "subject", "type": "input", "title": "Betreff"},
    {"name": "sender", "type": "input", "title": "Absender"},
    {"name": "email_document", "type": "relation", "title": "E-Mail-Vorlage", "allowed": ["document"], "allowed_document_types": ["email"]},
    {"name": "recipients", "type": "relations", "title": "Empfänger", "allowed": ["object"]},
    {"name": "recipient_count", "type": "number", "title": "Empfängeranzahl"},
    {"name": "sent_count", "type": "number", "title": "Versendet"},
    {"name": "failed_count", "type": "number", "title": "Fehlgeschlagen"}
  ]
}'::jsonb, 'newsletter_campaign', 'Newsletter'
WHERE NOT EXISTS (SELECT 1 FROM public.object_classes WHERE key = 'newsletter_campaign');
