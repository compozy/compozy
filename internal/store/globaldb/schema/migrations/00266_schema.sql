-- +goose Up
-- create "browser_certificate_trusts" table
CREATE TABLE `browser_certificate_trusts` (`profile_id` text NOT NULL, `browser_profile` text NOT NULL, `origin` text NOT NULL, `fingerprint` text NOT NULL, `error_code` text NOT NULL, `created_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `browser_profile`, `origin`, `fingerprint`, `error_code`), CONSTRAINT `0` FOREIGN KEY (`profile_id`, `browser_profile`) REFERENCES `browser_profiles` (`profile_id`, `id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- apply declarative trigger "browser_certificate_trusts_profile_owner_immutable" on table "browser_certificate_trusts"
-- +goose StatementBegin
CREATE TRIGGER browser_certificate_trusts_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_certificate_trusts
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
