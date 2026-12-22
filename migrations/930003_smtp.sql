-- +goose Up
ALTER TABLE newsletter_campaigns ADD COLUMN smtp_profile text NOT NULL DEFAULT '';
CREATE TABLE newsletter_mail_profiles (
 site_id bigint PRIMARY KEY REFERENCES public.sites(id) ON DELETE CASCADE,
 profile text NOT NULL
);
