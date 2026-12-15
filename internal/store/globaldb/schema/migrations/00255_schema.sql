-- +goose Up
-- create index "idx_sessions_label_scope" to table: "sessions"
CREATE UNIQUE INDEX `idx_sessions_label_scope` ON `sessions` (`profile_id`, `workspace_id`, `id`);
-- create "session_label_catalogs" table
CREATE TABLE `session_label_catalogs` (`profile_id` text NULL, `revision` integer NOT NULL, PRIMARY KEY (`profile_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (revision >= 0));
-- create "session_label_groups" table
CREATE TABLE `session_label_groups` (`id` text NULL, `profile_id` text NOT NULL, `name` text NOT NULL, `name_key` text NOT NULL, `mode` text NOT NULL, `position` integer NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (mode IN ('single', 'multiple')), CHECK (position >= 0));
-- create index "session_label_groups_profile_id_id" to table: "session_label_groups"
CREATE UNIQUE INDEX `session_label_groups_profile_id_id` ON `session_label_groups` (`profile_id`, `id`);
-- create index "session_label_groups_profile_id_name_key" to table: "session_label_groups"
CREATE UNIQUE INDEX `session_label_groups_profile_id_name_key` ON `session_label_groups` (`profile_id`, `name_key`);
-- create "session_labels" table
CREATE TABLE `session_labels` (`id` text NULL, `profile_id` text NOT NULL, `group_id` text NULL, `name` text NOT NULL, `name_key` text NOT NULL, `color` text NOT NULL, `position` integer NOT NULL, `archived_at` text NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`, `group_id`) REFERENCES `session_label_groups` (`profile_id`, `id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (position >= 0));
-- create index "session_labels_profile_id_id" to table: "session_labels"
CREATE UNIQUE INDEX `session_labels_profile_id_id` ON `session_labels` (`profile_id`, `id`);
-- create index "idx_session_labels_active_name" to table: "session_labels"
CREATE UNIQUE INDEX `idx_session_labels_active_name` ON `session_labels` (`profile_id`, `name_key`) WHERE archived_at IS NULL;
-- create index "idx_session_labels_order" to table: "session_labels"
CREATE INDEX `idx_session_labels_order` ON `session_labels` (`profile_id`, `group_id`, `archived_at`, `position`, `id`);
-- create index "idx_session_labels_archive" to table: "session_labels"
CREATE INDEX `idx_session_labels_archive` ON `session_labels` (`profile_id`, `id`) WHERE archived_at IS NOT NULL;
-- create "session_label_state" table
CREATE TABLE `session_label_state` (`session_id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `revision` integer NOT NULL, PRIMARY KEY (`session_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`, `workspace_id`, `session_id`) REFERENCES `sessions` (`profile_id`, `workspace_id`, `id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (revision >= 0));
-- create index "session_label_state_profile_id_session_id" to table: "session_label_state"
CREATE UNIQUE INDEX `session_label_state_profile_id_session_id` ON `session_label_state` (`profile_id`, `session_id`);
-- create "session_label_assignments" table
CREATE TABLE `session_label_assignments` (`profile_id` text NOT NULL, `session_id` text NOT NULL, `label_id` text NOT NULL, PRIMARY KEY (`session_id`, `label_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`, `label_id`) REFERENCES `session_labels` (`profile_id`, `id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`, `session_id`) REFERENCES `session_label_state` (`profile_id`, `session_id`) ON UPDATE CASCADE ON DELETE CASCADE);
-- create index "idx_session_label_assignments" to table: "session_label_assignments"
CREATE INDEX `idx_session_label_assignments` ON `session_label_assignments` (`profile_id`, `label_id`, `session_id`);
-- create "session_label_detached_values" table
CREATE TABLE `session_label_detached_values` (`profile_id` text NOT NULL, `session_id` text NOT NULL, `label_id` text NOT NULL, PRIMARY KEY (`session_id`, `label_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`, `label_id`) REFERENCES `session_labels` (`profile_id`, `id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`, `session_id`) REFERENCES `session_label_state` (`profile_id`, `session_id`) ON UPDATE CASCADE ON DELETE CASCADE);
-- create index "idx_session_label_detached_values" to table: "session_label_detached_values"
CREATE INDEX `idx_session_label_detached_values` ON `session_label_detached_values` (`profile_id`, `label_id`, `session_id`);
