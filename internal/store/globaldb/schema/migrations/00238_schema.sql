-- +goose Up
-- create "session_replacements" table
CREATE TABLE `session_replacements` (`source_session_id` text NOT NULL, `child_session_id` text NOT NULL, PRIMARY KEY (`source_session_id`), CONSTRAINT `0` FOREIGN KEY (`child_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`source_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "session_replacements_child_session_id" to table: "session_replacements"
CREATE UNIQUE INDEX `session_replacements_child_session_id` ON `session_replacements` (`child_session_id`);
