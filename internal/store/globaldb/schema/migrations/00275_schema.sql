-- +goose Up
-- add column "enrichment_route" to table: "model_catalog_sources"
ALTER TABLE `model_catalog_sources` ADD COLUMN `enrichment_route` text NOT NULL DEFAULT '';
