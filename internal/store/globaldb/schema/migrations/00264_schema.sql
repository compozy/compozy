-- +goose Up
-- create "session_reply_markers" table
CREATE TABLE `session_reply_markers` (`watch_id` text NOT NULL, `turn_id` text NOT NULL, `target_session_id` text NOT NULL, `fired_at` text NOT NULL, `content` text NOT NULL, PRIMARY KEY (`watch_id`, `turn_id`));
