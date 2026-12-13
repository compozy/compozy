-- +goose Up
-- create "extension_archive_capture_failures" table
CREATE TABLE `extension_archive_capture_failures` (`session_id` text NOT NULL, PRIMARY KEY (`session_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
