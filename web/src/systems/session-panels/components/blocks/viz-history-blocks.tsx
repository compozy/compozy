import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  ActivityLog,
  BranchGraph,
  ChecksTrack,
  ConflictMatrix,
  Disclosure,
  FindingsPanel,
} from "@compozy/ui";

import {
  activityLogModel,
  branchGraphModel,
  checksModel,
  conflictMatrixModel,
  findingsModel,
} from "../../lib/panel-viz-adapters";
import type { PanelBlock } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelVizHelp } from "./panel-viz-parts";

/** The latest entries an activity log shows before it folds the rest (`_uiux.md` S3.3). */
const ACTIVITY_LOG_RECENT = 6;

/**
 * `activity_log`: a plain-language story with side rails that fork and merge back. The latest
 * six entries stay visible; earlier ones fold behind "Show earlier activity".
 */
export function ActivityLogBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const entries = activityLogModel(block, locale);
  const recent = entries.slice(-ACTIVITY_LOG_RECENT);
  const earlier = entries.slice(0, Math.max(0, entries.length - ACTIVITY_LOG_RECENT));
  return (
    <div className="flex min-w-0 flex-col gap-3" data-slot="panel-activity-log-block">
      <ActivityLog
        emptyMessage={m.panels_no_activity_yet({}, { locale })}
        entries={recent}
        headerAccessory={<PanelVizHelp block={block} />}
        summary={block.summary}
        title={block.title ?? ""}
      />
      {earlier.length > 0 ? (
        <Disclosure
          label={m.panels_show_earlier_activity_length({ length: earlier.length }, { locale })}
          size="sm"
          variant="inline"
        >
          <ActivityLog entries={earlier} />
        </Disclosure>
      ) : null}
    </div>
  );
}

/** `branch_graph`: work landing on one branch, newest first, with the current head. */
export function BranchGraphBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { branch, headSha, commits } = branchGraphModel(block, locale);
  return (
    <div className="min-w-0" data-slot="panel-branch-graph-block">
      <BranchGraph
        branch={branch}
        commits={commits.map(commit => ({
          ...commit,
          authorAvatar: (
            <PanelMemberAvatar name={commit.sourceBranch ?? commit.author ?? commit.id} size={16} />
          ),
        }))}
        emptyMessage={m.panels_nothing_has_landed_yet({}, { locale })}
        headSha={headSha}
        headerAccessory={<PanelVizHelp block={block} />}
        title={block.title ?? ""}
      />
    </div>
  );
}

/** `conflict_matrix`: files by column with the overlapping line spans and how each settled. */
export function ConflictMatrixBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { columns, files } = conflictMatrixModel(block);
  return (
    <div className="min-w-0" data-slot="panel-conflict-matrix-block">
      <ConflictMatrix
        columns={columns}
        emptyMessage={m.panels_no_overlapping_edits({}, { locale })}
        files={files}
        headerAccessory={<PanelVizHelp block={block} />}
        title={block.title ?? ""}
      />
    </div>
  );
}

/** `findings`: reviewer progress with agreement and a filterable, read-only findings feed. */
export function FindingsBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { actors, findings } = findingsModel(block);
  return (
    <div className="min-w-0" data-slot="panel-findings-block">
      <FindingsPanel
        actors={actors.map(actor => ({
          ...actor,
          avatar: <PanelMemberAvatar name={actor.name} size={22} />,
        }))}
        emptyMessage={m.panels_no_findings_yet({}, { locale })}
        findings={findings}
        headerAccessory={<PanelVizHelp block={block} />}
        title={block.title ?? ""}
      />
    </div>
  );
}

/** `checks`: automated checks on one time axis; a failure expands to its excerpt. */
export function ChecksBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { items, totalDurationMs } = checksModel(block);
  return (
    <div className="min-w-0" data-slot="panel-checks-block">
      <ChecksTrack
        emptyMessage={m.panels_no_checks_yet({}, { locale })}
        headerAccessory={<PanelVizHelp block={block} />}
        items={items}
        summary={block.summary}
        title={block.title ?? ""}
        totalDurationMs={totalDurationMs}
      />
    </div>
  );
}
