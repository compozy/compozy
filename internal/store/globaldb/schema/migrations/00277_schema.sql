-- +goose Up
-- create "project_declaration_approvals" table
CREATE TABLE `project_declaration_approvals` (`profile_id` text NOT NULL, `workspace_id` text NOT NULL, `kind` text NOT NULL, `source` text NOT NULL, `name` text NOT NULL, `digest` text NOT NULL, `approved_at` text NOT NULL, PRIMARY KEY (`profile_id`, `workspace_id`, `kind`, `source`, `name`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "project_declaration_backfills" table
CREATE TABLE `project_declaration_backfills` (`profile_id` text NOT NULL, `workspace_id` text NOT NULL, PRIMARY KEY (`profile_id`, `workspace_id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- Record the upgrade population before the daemon can register another project.
INSERT INTO project_declaration_backfills (profile_id, workspace_id)
SELECT profiles.id, workspaces.id FROM profiles CROSS JOIN workspaces;
