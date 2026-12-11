-- +goose Up
-- create "extension_profile_lifecycle" table
CREATE TABLE `extension_profile_lifecycle` (`extension_name` text NOT NULL, `profile_id` text NOT NULL, `lifecycle_token` text NOT NULL, PRIMARY KEY (`extension_name`, `profile_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`extension_name`) REFERENCES `extensions` (`name`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (lifecycle_token <> ''));

-- Only installed extensions have profile runtimes. Dev-link enablement still uses the exception table.
INSERT INTO extension_profile_lifecycle (extension_name, profile_id, lifecycle_token)
SELECT p.extension_name, p.profile_id, p.lifecycle_token
FROM extension_profile_enablement p JOIN extensions e ON e.name = p.extension_name
WHERE p.lifecycle_token <> '';

-- Absence of an exception already enables the profile. Keep all disables.
DELETE FROM extension_profile_enablement WHERE enabled = 1;
UPDATE extension_profile_enablement SET lifecycle_token = '' WHERE lifecycle_token <> '';
