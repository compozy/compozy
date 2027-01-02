-- +goose Up
-- create "native_app_stops" table
CREATE TABLE `native_app_stops` (`session_id` text NOT NULL, PRIMARY KEY (`session_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
