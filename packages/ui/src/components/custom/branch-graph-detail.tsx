"use client";

import { useState } from "react";

import { Check, Copy, GitMerge } from "../../icons";
import { Button } from "../button";
import { MonoId } from "./mono-id";
import { VerticalRailsSvg } from "./branch-graph-gutter";
import type { ActiveLaneSegment, BranchGraphCommit } from "./branch-graph-rail";

export function CommitExpandedDetail({
  commit,
  gutterWidth,
  mainBelow,
  lanesBelow,
  highlightedId,
  onCopySha,
}: {
  commit: BranchGraphCommit;
  gutterWidth: number;
  mainBelow: "solid" | "dashed" | "none";
  lanesBelow: readonly ActiveLaneSegment[];
  highlightedId: string | null;
  onCopySha?: (sha: string) => void;
}) {
  const [copied, setCopied] = useState(false);

  const handleCopy = (sha: string) => {
    setCopied(true);
    onCopySha?.(sha);
  };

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

      <div className="my-1.5 ml-2 flex min-w-0 flex-1 flex-col gap-2.5 rounded-lg border border-line bg-canvas-soft p-3.5 text-meta text-muted-foreground">
        {commit.detail ? (
          <p className="m-0 text-small-body leading-relaxed text-fg">{commit.detail}</p>
        ) : null}

        {commit.conflictSummary ? (
          <p className="m-0 rounded-md border border-line bg-canvas px-3 py-2 font-mono text-xs leading-relaxed text-fg">
            {commit.conflictSummary}
          </p>
        ) : null}

        <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-xs">
          {commit.tag ? (
            <MonoId
              className="rounded-xs bg-surface-2 px-1.5 py-0.5 font-medium text-fg-strong"
              preserveCase
              value={commit.tag}
            />
          ) : null}
          {commit.sourceBranch ? (
            <span className="inline-flex items-center gap-1">
              <GitMerge aria-hidden="true" className="size-3 text-subtle" />
              <MonoId className="text-fg" value={commit.sourceBranch} />
            </span>
          ) : null}
          {commit.sourceSha && commit.sha ? (
            <span className="inline-flex items-center gap-1 font-mono text-subtle">
              <MonoId value={commit.sourceSha} />
              <span aria-hidden="true">→</span>
              <MonoId className="text-fg" value={commit.sha} />
            </span>
          ) : null}
          {commit.files !== undefined ? (
            <span className="tabular-nums">
              {commit.files} {commit.files === 1 ? "file" : "files"}
              {commit.added !== undefined && commit.removed !== undefined
                ? ` (+${commit.added} -${commit.removed})`
                : ""}
            </span>
          ) : null}
        </div>

        {commit.trailer || commit.sha ? (
          <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
            {commit.trailer ? (
              <MonoId
                className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs text-fg-2"
                preserveCase
                value={commit.trailer}
              />
            ) : (
              <span />
            )}
            {commit.sha ? (
              <Button
                onClick={() => handleCopy(commit.sha!)}
                size="xs"
                type="button"
                variant="quiet"
              >
                {copied ? (
                  <Check aria-hidden="true" className="size-3" />
                ) : (
                  <Copy aria-hidden="true" className="size-3" />
                )}
                {copied ? "Copied" : "Copy commit"}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
}
