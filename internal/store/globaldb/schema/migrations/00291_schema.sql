-- +goose Up
-- create "case_pull_request_sources" table
CREATE TABLE `case_pull_request_sources` (`case_id` text NOT NULL, `source_id` text NOT NULL, `origin_only` integer NOT NULL, `url` text NOT NULL, `observed_at` text NOT NULL, `through_seq` integer NOT NULL, PRIMARY KEY (`case_id`, `source_id`, `origin_only`, `url`), CONSTRAINT `0` FOREIGN KEY (`case_id`) REFERENCES `cases` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
