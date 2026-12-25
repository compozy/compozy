-- +goose Up
-- add column "enrichment_route" to table: "model_catalog_rows"
ALTER TABLE `model_catalog_rows` ADD COLUMN `enrichment_route` text NOT NULL DEFAULT '';
