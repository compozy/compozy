import { useState } from "react";

import {
  BranchGraph,
  ConflictMatrix,
  Disclosure,
  HelpTip,
  MonoId,
  StateGlyph,
  toast,
  type BranchGraphCommit,
  type ConflictMatrixColumn,
  type ConflictMatrixFile,
} from "@compozy/ui";
import { Check } from "@compozy/ui/icons";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { selectSpecCounts } from "../spec-cycle-shared/fixtures/snapshots";
import { isoAgo } from "../spec-cycle-shared/fixtures/time";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { PinnedRelative } from "../spec-cycle-shared/spec-time";
import { SpecWindow } from "../spec-cycle-shared/spec-window";

export interface IntegrationPreset {
  snapshot: SpecCycleSnapshot;
  commits: readonly BranchGraphCommit[];
  defaultExpandedId?: string | null;
  columns?: readonly ConflictMatrixColumn[];
  files?: readonly ConflictMatrixFile[];
  defaultResolved?: Record<string, string>;
}

interface OverlappingFileInfo {
  file: ConflictMatrixFile;
  columnIds: string[];
  fromLine: number;
  toLine: number;
}

function findOverlappingFile(files?: readonly ConflictMatrixFile[]): OverlappingFileInfo | null {
  if (!files) return null;
  for (const file of files) {
    const ids = new Set<string>();
    let fromLine = Infinity;
    let toLine = -Infinity;
    file.edits.forEach((a, idx) => {
      file.edits.slice(idx + 1).forEach(b => {
        if (a.columnId === b.columnId) return;
        const [a0, a1] = [Math.min(a.lines[0], a.lines[1]), Math.max(a.lines[0], a.lines[1])];
        const [b0, b1] = [Math.min(b.lines[0], b.lines[1]), Math.max(b.lines[0], b.lines[1])];
        if (a0 > b1 || b0 > a1) return;
        ids.add(a.columnId).add(b.columnId);
        fromLine = Math.min(fromLine, a0, b0);
        toLine = Math.max(toLine, a1, b1);
      });
    });
    if (ids.size > 0) {
      return { file, columnIds: [...ids], fromLine, toLine };
    }
  }
  return null;
}

function integrationStorySentence(
  snapshot: SpecCycleSnapshot,
  commits: readonly BranchGraphCommit[],
  overlap: OverlappingFileInfo | null,
  allResolved: boolean
): string {
  const counts = selectSpecCounts(snapshot);
  if (commits.length === 0) {
    return "No parts have landed yet. Finished work will appear here in the order it combines.";
  }
  if (overlap && !allResolved) {
    return "The conductor is combining two parts that edited the same file. No input is needed.";
  }
  if (overlap && allResolved) {
    return "The conductor resolved the file overlap, and finished parts are combining cleanly again.";
  }
  if (commits.some(c => c.status === "failed")) {
    return "The newest part stopped before landing because a test failed. Previously landed work is untouched.";
  }
  const landed = commits.filter(c => c.status === "landed").length;
  if (counts.slicesTotal > 0 && landed >= counts.slicesTotal) {
    return `All ${landed} parts have landed cleanly onto the shared branch and are ready for review.`;
  }
  const active = commits.some(c => c.status === "integrating");
  return active
    ? `${landed} of ${counts.slicesTotal} parts have landed cleanly, and one more is combining right now.`
    : `${landed} of ${counts.slicesTotal} parts have landed cleanly onto the shared branch.`;
}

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

/**
 * Integration tab (`spec-cycle-04-integration`): story sentence, read-only conductor
 * conflict status paired with visible `ConflictMatrix` when files overlap, always-visible
 * AffectUI `BranchGraph` history, and collapsed `Technical details`.
 */
export function IntegrationScreen({ preset }: { preset: IntegrationPreset }) {
  const [panelOpen, setPanelOpen] = useState(true);
  const [filesOpen, setFilesOpen] = useState(false);
  const resolved = preset.defaultResolved ?? {};

  const commitsWithAvatars: BranchGraphCommit[] = preset.commits.map(commit => ({
    ...commit,
    authorAvatar: (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: commit.sourceBranch ?? commit.id }}
        label={commit.authorName}
        quietIdle
        size={16}
        still
      />
    ),
  }));

  const overlap = findOverlappingFile(preset.files);
  const keptColumnId = overlap ? resolved[overlap.file.path] : undefined;
  const allResolved = Boolean(overlap && keptColumnId);
  const conflictCommit = preset.commits.find(c => c.status === "conflict") ?? null;

  return (
    <SpecWindow
      onPanelOpenChange={setPanelOpen}
      overlay={
        <SpecFilesDialog
          files={preset.snapshot.files}
          onOpenChange={setFilesOpen}
          open={filesOpen}
          slug={preset.snapshot.slug}
          title={preset.snapshot.title}
        />
      }
      panel={
        <SpecCyclePanel
          activeTab="integration"
          onClose={() => setPanelOpen(false)}
          onOpenFiles={() => setFilesOpen(true)}
          snapshot={preset.snapshot}
        >
          <div
            className="@container/spec-integration flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-integration:px-6"
            data-testid="spec-integration-body"
          >
            <p
              className="m-0 text-body leading-relaxed text-fg"
              data-testid="spec-integration-story"
            >
              {integrationStorySentence(preset.snapshot, preset.commits, overlap, allResolved)}
            </p>

            {overlap && preset.columns && preset.files ? (
              <div className="flex flex-col gap-5">
                <ConductorConflictCard
                  columns={preset.columns}
                  conflictCommit={conflictCommit}
                  keptColumnId={keptColumnId}
                  overlap={overlap}
                />
                <ConflictMatrix
                  columns={preset.columns}
                  files={preset.files}
                  headerAccessory={
                    <HelpTip label="About overlapping files">
                      Shows which parts touched the same files in parallel. Highlighted bars mark
                      lines the conductor is combining.
                    </HelpTip>
                  }
                  hideFocusCard
                  resolved={resolved}
                  title="Overlapping files"
                />
              </div>
            ) : null}

            <BranchGraph
              branch={preset.snapshot.integrationBranch}
              commits={commitsWithAvatars}
              defaultExpandedId={preset.defaultExpandedId}
              headerAccessory={
                <HelpTip label="About landed changes">
                  Each finished part branches off, gets tested, and lands onto the shared branch in
                  order (squashed into one clean commit). Click any row to inspect files and commit
                  details.
                </HelpTip>
              }
              headSha={preset.snapshot.integrationHead}
              onCopySha={sha => toast.success(`Copied ${sha}`)}
              title="Landed changes"
            />

            <Disclosure
              label={
                <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
                  <span className="text-small-body font-medium text-fg-2">Technical details</span>
                  <span className="truncate text-xs font-normal text-subtle tabular-nums">
                    {!overlap && preset.files && preset.files.length > 0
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
                    <MonoId value={preset.snapshot.integrationBranch} />
                  </dd>
                  {preset.snapshot.integrationHead ? (
                    <>
                      <dt className="text-subtle">Latest commit</dt>
                      <dd className="m-0 text-fg">
                        <MonoId value={preset.snapshot.integrationHead} />
                      </dd>
                    </>
                  ) : null}
                </dl>

                {!overlap && preset.columns && preset.files && preset.files.length > 0 ? (
                  <ConflictMatrix
                    columns={preset.columns}
                    files={preset.files}
                    resolved={resolved}
                    title="File overlap check"
                  />
                ) : null}
              </div>
            </Disclosure>
          </div>
        </SpecCyclePanel>
      }
      panelOpen={panelOpen}
      snapshot={preset.snapshot}
    />
  );
}
