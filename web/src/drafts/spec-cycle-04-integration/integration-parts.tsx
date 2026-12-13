import {
  ConflictMatrix,
  Disclosure,
  HelpTip,
  MonoId,
  StateGlyph,
  type BranchGraphCommit,
  type ConflictMatrixColumn,
  type ConflictMatrixFile,
} from "@compozy/ui";
import { Check } from "@compozy/ui/icons";

import { isoAgo } from "../spec-cycle-shared/fixtures/time";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { PinnedRelative } from "../spec-cycle-shared/spec-time";
import type { OverlappingFileInfo } from "./integration-story";

function ConductorConflictCard({
  overlap,
  columns,
  conflictCommit,
  keptColumnId,
}: {
  overlap: OverlappingFileInfo;
  columns: readonly ConflictMatrixColumn[];
  conflictCommit: BranchGraphCommit | null;
  keptColumnId?: string;
}) {
  const partNames = overlap.columnIds.map(id => columns.find(c => c.id === id)?.subtitle ?? id);
  const keptName = keptColumnId
    ? (columns.find(c => c.id === keptColumnId)?.subtitle ?? keptColumnId)
    : null;

  return (
    <section aria-label="File overlap status" className="flex flex-col gap-3">
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">
          {keptName ? "Overlap resolved" : "Handled by conductor"}
        </h3>
        <HelpTip label="About overlapping file edits">
          When parallel parts touch the same file, the conductor combines both changes on the shared
          branch and re-runs tests automatically.
        </HelpTip>
      </div>

      <div
        className="flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4"
        data-slot="integration-conflict-status"
      >
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            {keptName ? (
              <Check aria-hidden="true" className="size-3.5 text-fg-2" />
            ) : (
              <StateGlyph aria-hidden="true" size="sm" state="running" />
            )}
            <span className="font-medium text-muted-foreground">File overlap</span>
            <PinnedRelative
              className="ml-auto shrink-0 text-xs text-subtle"
              iso={isoAgo(keptName ? 2 : 4)}
            />
          </div>
          <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
            {keptName
              ? "Status polling routes combined cleanly"
              : "Status polling routes edited by two parts"}
          </h4>
        </div>

        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">
          {keptName
            ? `Kept ${keptName}'s async streaming handoff alongside instant downloads.`
            : `Merging ${partNames.join(" and ")}, then running the export tests before landing.`}
        </p>

        <ul className="m-0 flex list-none flex-col gap-2 p-0">
          {overlap.columnIds.map(colId => {
            const col = columns.find(c => c.id === colId);
            const edit = overlap.file.edits.find(e => e.columnId === colId);
            const isKept = keptColumnId === colId;
            return (
              <li
                className="flex flex-col gap-0.5 rounded-md border border-line-soft bg-canvas px-3.5 py-2.5"
                key={colId}
              >
                <span className="flex items-center justify-between gap-2 text-small-body font-medium text-fg-strong">
                  <span className="truncate">{col?.subtitle ?? col?.label ?? colId}</span>
                  {isKept ? (
                    <span className="shrink-0 whitespace-nowrap rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                      Kept
                    </span>
                  ) : null}
                </span>
                {edit?.summary ? (
                  <span className="text-meta leading-relaxed text-muted-foreground">
                    {edit.summary}
                  </span>
                ) : null}
              </li>
            );
          })}
        </ul>

        <Disclosure label="Technical details" size="sm" variant="inline">
          <div className="flex flex-col gap-2.5 text-xs text-muted-foreground">
            <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5">
              <dt className="text-subtle">File</dt>
              <dd className="m-0 min-w-0 truncate text-fg">
                <MonoId value={`${overlap.file.path} (L${overlap.fromLine}-${overlap.toLine})`} />
              </dd>
              <dt className="text-subtle">Parts</dt>
              <dd className="m-0 flex flex-wrap gap-1.5">
                {overlap.columnIds.map(id => (
                  <MonoId
                    className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-fg"
                    key={id}
                    preserveCase
                    value={id}
                  />
                ))}
              </dd>
              {conflictCommit?.sourceBranch ? (
                <>
                  <dt className="text-subtle">Branch</dt>
                  <dd className="m-0 text-fg">
                    <MonoId value={conflictCommit.sourceBranch} />
                  </dd>
                </>
              ) : null}
            </dl>
            {conflictCommit?.conflictSummary ? (
              <pre className="m-0 overflow-x-auto rounded-md border border-line bg-canvas px-3 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap text-fg">
                {conflictCommit.conflictSummary}
              </pre>
            ) : null}
          </div>
        </Disclosure>
      </div>
    </section>
  );
}

/** Read-only conductor status card paired with the visible overlap matrix. */
export function IntegrationOverlapSection({
  overlap,
  columns,
  matrixFiles,
  conflictCommit,
  keptColumnId,
}: {
  overlap: OverlappingFileInfo | null;
  columns?: readonly ConflictMatrixColumn[];
  matrixFiles?: readonly ConflictMatrixFile[];
  conflictCommit: BranchGraphCommit | null;
  keptColumnId?: string;
}) {
  if (!overlap || !columns || !matrixFiles) return null;
  return (
    <div className="flex flex-col gap-5">
      <ConductorConflictCard
        columns={columns}
        conflictCommit={conflictCommit}
        keptColumnId={keptColumnId}
        overlap={overlap}
      />
      <ConflictMatrix
        columns={columns}
        files={matrixFiles}
        headerAccessory={
          <HelpTip label="About overlapping files">
            Shows which parts touched the same files in parallel. Highlighted bars mark lines the
            conductor is combining.
          </HelpTip>
        }
        hideFocusCard
        title="Overlapping files"
      />
    </div>
  );
}

/** Collapsed branch facts, plus the clean overlap check when no file overlaps. */
export function IntegrationTechnicalDetails({
  snapshot,
  hasOverlap,
  files,
  columns,
  matrixFiles,
}: {
  snapshot: SpecCycleSnapshot;
  hasOverlap: boolean;
  files?: readonly ConflictMatrixFile[];
  columns?: readonly ConflictMatrixColumn[];
  matrixFiles?: readonly ConflictMatrixFile[];
}) {
  return (
    <Disclosure
      label={
        <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
          <span className="text-small-body font-medium text-fg-2">Technical details</span>
          <span className="truncate text-xs font-normal text-subtle tabular-nums">
            {!hasOverlap && files && files.length > 0
              ? "0 conflicts · branch & commit"
              : "Branch & commit"}
          </span>
        </span>
      }
      size="md"
      variant="framed"
    >
      <div className="flex flex-col gap-5 p-4">
        <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 text-meta">
          <dt className="text-subtle">Branch</dt>
          <dd className="m-0 min-w-0 truncate text-fg">
            <MonoId value={snapshot.integrationBranch} />
          </dd>
          {snapshot.integrationHead ? (
            <>
              <dt className="text-subtle">Latest commit</dt>
              <dd className="m-0 text-fg">
                <MonoId value={snapshot.integrationHead} />
              </dd>
            </>
          ) : null}
        </dl>

        {!hasOverlap && columns && matrixFiles && matrixFiles.length > 0 ? (
          <ConflictMatrix columns={columns} files={matrixFiles} title="File overlap check" />
        ) : null}
      </div>
    </Disclosure>
  );
}
