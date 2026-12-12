"use client";

import { GitMerge } from "../../icons";
import { VerticalRailsSvg } from "./branch-graph-gutter";
import type { ActiveLaneSegment, BranchGraphCommit } from "./branch-graph-rail";
import { MonoId } from "./mono-id";

function changeSizeText(commit: BranchGraphCommit): string | null {
  if (commit.files === undefined) return null;
  const files = `${commit.files} ${commit.files === 1 ? "file" : "files"}`;
  if (commit.added === undefined || commit.removed === undefined) return files;
  return `${files} (+${commit.added} -${commit.removed})`;
}

function conflictCountText(commit: BranchGraphCommit): string | null {
  const count = commit.conflictCount ?? 0;
  if (count <= 0) return null;
  return `${count} ${count === 1 ? "overlapping file" : "overlapping files"}`;
}

/** Technical facts of one commit: tag, source branch, SHA pair, size, overlaps and author. */
function CommitFacts({ commit }: { commit: BranchGraphCommit }) {
  const sizeText = changeSizeText(commit);
  const conflictText = conflictCountText(commit);
  return (
    <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-xs">
      {commit.tag ? (
        <MonoId
          className="rounded-xs bg-surface-2 px-1.5 py-0.5 font-medium text-fg-strong"
          preserveCase
          value={commit.tag}
        />
      ) : null}
      {commit.sourceBranch ? (
        <span className="inline-flex min-w-0 items-center gap-1">
          <GitMerge aria-hidden="true" className="size-3 text-subtle" />
          <MonoId className="text-fg" value={commit.sourceBranch} />
        </span>
      ) : null}
      {commit.sha ? (
        <span className="inline-flex items-center gap-1 font-mono text-subtle">
          {commit.sourceSha ? (
            <>
              <MonoId value={commit.sourceSha} />
              <span aria-hidden="true">→</span>
            </>
          ) : null}
          <MonoId className="text-fg" copy copyLabel="Copy commit" value={commit.sha} />
        </span>
      ) : null}
      {sizeText ? <span className="tabular-nums">{sizeText}</span> : null}
      {conflictText ? <span className="tabular-nums text-fg-2">{conflictText}</span> : null}
      {commit.author ? (
        <span className="inline-flex items-center gap-1.5 text-subtle">
          {commit.authorAvatar}
          {commit.author}
        </span>
      ) : null}
    </div>
  );
}

export function CommitExpandedDetail({
  commit,
  gutterWidth,
  mainBelow,
  lanesBelow,
  highlightedId,
}: {
  commit: BranchGraphCommit;
  gutterWidth: number;
  mainBelow: "solid" | "dashed" | "none";
  lanesBelow: readonly ActiveLaneSegment[];
  highlightedId: string | null;
}) {
  return (
    <div className="relative flex" data-slot="branch-graph-detail">
      <div className="relative shrink-0 self-stretch" style={{ width: gutterWidth }}>
        <VerticalRailsSvg
          gutterWidth={gutterWidth}
          highlightedId={highlightedId}
          lanesBelow={lanesBelow}
          mainBelow={mainBelow}
        />
      </div>

      <div className="my-1.5 ms-2 flex min-w-0 flex-1 flex-col gap-2.5 rounded-lg border border-line bg-canvas-soft p-3.5 wrap-anywhere text-meta text-muted-foreground">
        {commit.detail ? (
          <p className="m-0 text-small-body leading-relaxed text-fg">{commit.detail}</p>
        ) : null}

        {commit.conflictSummary ? (
          <p className="m-0 rounded-md border border-line bg-canvas px-3 py-2 font-mono text-xs leading-relaxed text-fg">
            {commit.conflictSummary}
          </p>
        ) : null}

        <CommitFacts commit={commit} />

        {commit.trailer ? (
          <code
            className="max-w-full self-start rounded-xs bg-surface-2 px-1.5 py-0.5 font-mono text-xs whitespace-pre-wrap wrap-anywhere text-fg-2 select-text"
            dir="ltr"
          >
            {commit.trailer}
          </code>
        ) : null}
      </div>
    </div>
  );
}
