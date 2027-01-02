-- +goose Up
-- create "project_clones" table
CREATE TABLE `project_clones` (`repository_key` text NOT NULL, `clone_id` text NOT NULL, `staging_path` text NOT NULL, `final_path` text NOT NULL, `state` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`repository_key`), CHECK (state IN ('cloning', 'complete')));
-- create index "project_clones_clone_id" to table: "project_clones"
CREATE UNIQUE INDEX `project_clones_clone_id` ON `project_clones` (`clone_id`);
