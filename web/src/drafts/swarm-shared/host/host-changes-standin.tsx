/**
 * Pure stand-in for the built-in Changes right panel (`_uiux.md` §S2 `from-review`).
 * Production `SessionChangesTab` and `SessionChangesHeader` pull daemon query hooks
 * through `BaseRefSelector`; this quiet stand-in mirrors the real Changes header and file list
 * so switching between Changes and an extension panel works interactively.
 */
import {
  ChevronDown,
  ChevronRight,
  Columns2,
  FileDiff,
  GitPullRequest,
  ListTree,
  RefreshCw,
  Rows3,
  X,
} from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Eyebrow, Pill, cn } from "@compozy/ui";

interface ChangedFileEntry {
  path: string;
  additions: number;
  deletions: number;
  status: "modified" | "added";
  preview: readonly string[];
}

const SAMPLE_CHANGED_FILES: readonly ChangedFileEntry[] = [
  {
    path: "migrations/0042_ledger_entries.sql",
    additions: 64,
    deletions: 0,
    status: "added",
    preview: [
      "+ CREATE TABLE ledger_entries (",
      "+   id TEXT PRIMARY KEY,",
      "+   invoice_id TEXT NOT NULL REFERENCES invoices(id),",
      "+   amount_cents INTEGER NOT NULL",
      "+ );",
    ],
  },
  {
    path: "internal/billing/ledger_store.go",
    additions: 52,
    deletions: 28,
    status: "modified",
    preview: [
      "- return s.readLegacyInvoices(ctx, query)",
      "+ return s.readDualLedger(ctx, query)",
    ],
  },
  {
    path: "web/src/systems/billing/invoices-table.tsx",
    additions: 32,
    deletions: 14,
    status: "modified",
    preview: [
      "- const rows = data.legacyRows;",
      "+ const rows = data.ledgerRows;",
    ],
  },
];

export interface HostChangesStandInProps {
  branchName?: string;
  baseRef?: string;
  prNumber?: number;
  onClose?: () => void;
}

export function HostChangesStandIn({
  branchName = "feat/billing-ledger",
  baseRef = "main",
  prNumber = 944,
  onClose,
}: HostChangesStandInProps) {
  const [scope, setScope] = useState<"branch" | "uncommitted">("branch");
  const [diffMode, setDiffMode] = useState<"unified" | "split">("unified");
  const [expandedPath, setExpandedPath] = useState<string | null>(SAMPLE_CHANGED_FILES[0]!.path);

  return (
    <section
      aria-label="Changes panel"
      className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-canvas text-fg"
      data-testid="host-changes-panel-standin"
    >
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-line px-4">
        <FileDiff aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        <span className="text-item-title font-medium text-fg-strong">Changes</span>
        <span className="ml-1 flex items-center gap-1.5 text-micro tabular-nums">
          <span className="text-success">+148</span>
          <span className="text-destructive">−42</span>
        </span>
        {onClose ? (
          <Button
            aria-label="Close Changes panel"
            className="ml-auto shrink-0"
            onClick={onClose}
            size="icon-sm"
            type="button"
            variant="quiet"
          >
            <X aria-hidden="true" className="size-4" />
          </Button>
        ) : null}
      </div>

      <div className="flex h-9 shrink-0 items-center gap-1.5 border-b border-line-soft px-3">
        <Button
          aria-label={`Scope: ${scope === "branch" ? "Branch" : "Uncommitted"}`}
          onClick={() => setScope(prev => (prev === "branch" ? "uncommitted" : "branch"))}
          size="xs"
          type="button"
          variant="quiet"
        >
          <span>{scope === "branch" ? "Branch" : "Uncommitted"}</span>
          <ChevronDown aria-hidden="true" className="size-3" />
        </Button>
        {scope === "branch" ? (
          <span className="flex min-w-0 items-center gap-1 text-micro text-muted-foreground">
            <span className="truncate font-mono text-fg-2">{branchName}</span>
            <span aria-hidden="true">→</span>
            <span className="shrink-0 font-mono text-fg-2">{baseRef}</span>
          </span>
        ) : null}
        <span className="inline-flex shrink-0 items-center gap-1 rounded-pill px-1.5 font-mono text-micro text-fg-2">
          <GitPullRequest aria-hidden="true" className="size-3" />#{prNumber}
        </span>
        <div className="ml-auto flex shrink-0 items-center gap-0.5">
          <Button aria-label="Refresh changes" size="icon-xs" type="button" variant="quiet">
            <RefreshCw aria-hidden="true" className="size-3.5" />
          </Button>
          <Button
            aria-label={diffMode === "split" ? "Unified diff" : "Split diff"}
            aria-pressed={diffMode === "split"}
            onClick={() => setDiffMode(prev => (prev === "split" ? "unified" : "split"))}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            {diffMode === "split" ? (
              <Rows3 aria-hidden="true" className="size-3.5" />
            ) : (
              <Columns2 aria-hidden="true" className="size-3.5" />
            )}
          </Button>
          <Button aria-label="Toggle files tree" size="icon-xs" type="button" variant="quiet">
            <ListTree aria-hidden="true" className="size-3.5" />
          </Button>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3">
        <div className="flex items-center justify-between">
          <Eyebrow className="text-muted-foreground">Changed files</Eyebrow>
          <span className="text-micro text-subtle tabular-nums">
            {SAMPLE_CHANGED_FILES.length} files
          </span>
        </div>

        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {SAMPLE_CHANGED_FILES.map(file => {
            const open = expandedPath === file.path;
            return (
              <li key={file.path}>
                <button
                  aria-expanded={open}
                  className="flex w-full items-center gap-2 rounded-md px-1.5 py-1.5 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
                  onClick={() => setExpandedPath(open ? null : file.path)}
                  type="button"
                >
                  <ChevronRight
                    aria-hidden="true"
                    className={cn(
                      "size-3.5 shrink-0 text-subtle transition-transform duration-base ease-out motion-reduce:transition-none",
                      open && "rotate-90"
                    )}
                  />
                  <span className="min-w-0 flex-1 truncate font-mono text-micro text-fg">
                    {file.path}
                  </span>
                  <Pill size="xs" tone="neutral">
                    {file.status}
                  </Pill>
                  <span className="shrink-0 text-micro tabular-nums">
                    <span className="text-success">+{file.additions}</span>{" "}
                    {file.deletions > 0 ? (
                      <span className="text-destructive">−{file.deletions}</span>
                    ) : null}
                  </span>
                </button>
                {open ? (
                  <pre className="mt-1.5 overflow-x-auto rounded-md border border-line-soft bg-code-bg px-3 py-2 font-mono text-badge leading-relaxed text-fg-2">
                    {file.preview.join("\n")}
                  </pre>
                ) : null}
              </li>
            );
          })}
        </ul>
      </div>
    </section>
  );
}
