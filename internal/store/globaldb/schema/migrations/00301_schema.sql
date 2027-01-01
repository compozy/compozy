-- +goose Up
-- create "agent_deliveries" table
CREATE TABLE `agent_deliveries` (`dedupe_key` text NOT NULL, `kind` text NOT NULL, `title` text NOT NULL, `ref` text NOT NULL, `digest` text NOT NULL DEFAULT '', `file_size` integer NOT NULL DEFAULT 0, `first_at` text NOT NULL, `last_at` text NOT NULL, PRIMARY KEY (`dedupe_key`), CHECK (kind IN ('file','report','pull_request')));
-- create "agent_delivery_sources" table
CREATE TABLE `agent_delivery_sources` (`delivery_id` text NOT NULL, `profile_id` text NOT NULL, `workspace_id` text NULL, `agent_name` text NOT NULL, `source_agent` text NOT NULL, `session_id` text NOT NULL, `session_title` text NOT NULL DEFAULT '', `turn_id` text NOT NULL DEFAULT '', `title` text NOT NULL, `proof` text NOT NULL, `forge_account` text NOT NULL DEFAULT '', `repo_key` text NOT NULL DEFAULT '', `branch` text NOT NULL DEFAULT '', `pr_number` integer NOT NULL DEFAULT 0, `checkout_root` text NOT NULL DEFAULT '', `at` text NOT NULL, PRIMARY KEY (`delivery_id`, `session_id`, `turn_id`, `repo_key`, `branch`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `2` FOREIGN KEY (`delivery_id`) REFERENCES `agent_deliveries` (`dedupe_key`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (proof IN ('declared','proven')));
-- create index "agent_delivery_scope" to table: "agent_delivery_sources"
CREATE INDEX `agent_delivery_scope` ON `agent_delivery_sources` (`profile_id`, `agent_name`, `workspace_id`, `at` DESC);
-- create index "agent_delivery_forge" to table: "agent_delivery_sources"
CREATE INDEX `agent_delivery_forge` ON `agent_delivery_sources` (`workspace_id`, `repo_key`, `branch`, `session_id`);
-- apply declarative trigger "agent_delivery_last_source" on table "agent_delivery_sources"
-- +goose StatementBegin
CREATE TRIGGER agent_delivery_last_source AFTER DELETE ON agent_delivery_sources
WHEN NOT EXISTS (SELECT 1 FROM agent_delivery_sources WHERE delivery_id=OLD.delivery_id)
BEGIN
    DELETE FROM agent_deliveries WHERE dedupe_key=OLD.delivery_id;
END;
-- +goose StatementEnd
-- apply declarative trigger "agent_delivery_session_cursor" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER agent_delivery_session_cursor AFTER DELETE ON sessions
BEGIN
    DELETE FROM app_metadata WHERE key='agent_output.cursor.' || OLD.id;
END;
-- +goose StatementEnd

-- Only numbered links identify a delivery. The reply index starts at this upgrade.
INSERT INTO app_metadata(key,value,updated_at)
VALUES ('agent_output.start',strftime('%Y-%m-%dT%H:%M:%f000000Z','now'),strftime('%Y-%m-%dT%H:%M:%f000000Z','now'));

CREATE TEMP TABLE agent_output_upgrade AS
WITH candidates AS (
    SELECT l.*, s.profile_id, s.agent_name AS source_agent, coalesce(r.agent_name,s.agent_name) AS owner,
        coalesce(s.name,'') AS session_title, s.updated_at, f.origin_observation IS NOT NULL AS origin_only,
        lower(coalesce(nullif(json_extract(f.origin_observation,'$.canonical_origin'),''),l.repo_key)) AS origin,
        CASE WHEN f.origin_observation IS NULL THEN f.pr_number ELSE json_extract(f.origin_observation,'$.number') END AS seen,
        CASE WHEN f.origin_observation IS NULL THEN f.lookup_state ELSE json_extract(f.origin_observation,'$.lookup_state') END AS lookup,
        CASE WHEN f.origin_observation IS NULL THEN f.pr_url ELSE json_extract(f.origin_observation,'$.url') END AS url,
        CASE WHEN f.origin_observation IS NULL THEN f.title ELSE json_extract(f.origin_observation,'$.title') END AS pr_title
    FROM session_work_links l
    JOIN sessions s ON s.id=l.session_id AND s.workspace_id=l.workspace_id
    LEFT JOIN sessions r ON r.id=s.root_session_id AND r.profile_id=s.profile_id
    LEFT JOIN forge_pull_requests f ON f.workspace_id=l.workspace_id AND f.repo_key=l.repo_key AND f.branch=l.branch
    WHERE l.unlinked=0 AND l.pr_number>0
)
SELECT *, origin||'#'||pr_number AS ref,
    CASE WHEN lookup='ok' AND seen=pr_number AND ((origin_only AND coalesce(url,'')='') OR
        lower(url) IN ('https://'||origin||'/pull/'||pr_number,'https://'||origin||'/pulls/'||pr_number,
        'https://'||origin||'/-/merge_requests/'||pr_number,'https://'||origin||'/pull-requests/'||pr_number))
    THEN 'proven' ELSE 'declared' END AS proof
FROM candidates
WHERE origin GLOB '?*/?*/?*' AND origin NOT GLOB '*[ @?#:]*' AND origin NOT LIKE '%//%';

INSERT INTO agent_deliveries(dedupe_key,kind,title,ref,first_at,last_at)
SELECT 'pr:'||ref,'pull_request',ref,ref,min(updated_at),max(updated_at)
FROM agent_output_upgrade GROUP BY ref;

INSERT INTO agent_delivery_sources(delivery_id,profile_id,workspace_id,agent_name,source_agent,
    session_id,session_title,title,proof,repo_key,branch,pr_number,at)
SELECT 'pr:'||ref,profile_id,workspace_id,owner,source_agent,session_id,session_title,
    CASE WHEN proof='proven' THEN trim('#'||pr_number||' '||coalesce(pr_title,'')) ELSE ref END,
    proof,repo_key,branch,pr_number,updated_at
FROM agent_output_upgrade;

DROP TABLE temp.agent_output_upgrade;
