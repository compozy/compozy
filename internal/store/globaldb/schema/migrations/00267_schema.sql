-- +goose Up
-- create "session_storage_conversions" table
CREATE TABLE `session_storage_conversions` (`session_id` text NOT NULL, `format` integer NOT NULL, `outcome` text NOT NULL, `finished_at` text NOT NULL, PRIMARY KEY (`session_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (format > 0), CHECK (outcome IN ('converted', 'failed')));
