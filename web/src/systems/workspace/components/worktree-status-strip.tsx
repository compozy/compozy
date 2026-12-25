import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlertIcon, GitMergeIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Eyebrow, MonoId, Pill, cn } from "@compozy/ui";

import { isSingular } from "@/lib/plural";

import type { WorktreeForgeCapabilities, WorktreeStatusPayload } from "../types";
import { WorktreeAheadBehindSignal, WorktreeDirtySignal } from "./worktree-signal-parts";

interface WorktreeStatusStripProps {
  status: WorktreeStatusPayload["status"];
  forgeStatus?: WorktreeStatusPayload["forge"] | undefined;
  /** Absent ⇒ no forge serves this remote: the PR cell does not exist. */
  forge?: WorktreeForgeCapabilities;
  /** Relative stamps for remote-derived values, when they have aged. */
  staleLabel?: string;
}

interface CellProps {
  field: string;
  label: string;
  children: ReactNode;
  tone?: "success" | "warning" | "destructive" | "neutral";
  unknown?: boolean;
  detached?: boolean;
}

function Cell({ field, label, children, tone, unknown, detached }: CellProps) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "flex min-w-0 flex-col gap-1 px-3.5 py-2.5",
        "[&+&]:border-s [&+&]:border-line-soft",
        "@max-sm/status:w-full @max-sm/status:[&+&]:border-t @max-sm/status:[&+&]:border-s-0"
      )}
      data-detached={detached ? "" : undefined}
      data-field={field}
      data-slot="worktree-status-cell"
      data-tone={tone}
      data-unknown={unknown ? "" : undefined}
    >
      <dt>
        <Eyebrow>{label}</Eyebrow>
      </dt>
      <dd
        aria-label={unknown ? m.workspace_not_read({}, { locale }) : undefined}
        className={cn(
          "flex min-h-4.5 flex-wrap items-center wrap-anywhere gap-1.5 text-small-body font-medium text-fg",
          tone === "destructive" && "text-destructive",
          tone === "warning" && "text-warning",
          tone === "success" && "text-success",
          unknown && "font-normal text-faint"
        )}
        data-slot="worktree-status-value"
      >
        {children}
      </dd>
    </div>
  );
}

function BranchCell({ status }: { status: WorktreeStatusPayload["status"] }) {
  const locale = useLocale();

  if (status.detached === true && status.head_sha) {
    return (
      <Cell detached field="branch" label={m.workspace_branch({}, { locale })}>
        <span className="text-muted-foreground">{m.workspace_pinned_at({}, { locale })}</span>
        <MonoId dir="ltr" preserveCase size="sm" value={status.head_sha.slice(0, 7)} />
      </Cell>
    );
  }
  if (!status.branch) {
    return (
      <Cell field="branch" label={m.workspace_branch({}, { locale })} unknown>
        —
      </Cell>
    );
  }
  return (
    <Cell field="branch" label={m.workspace_branch({}, { locale })}>
      <MonoId
        dir="ltr"
        copy
        copyLabel={m.workspace_copy_branch({}, { locale })}
        preserveCase
        size="sm"
        value={status.branch}
      />
    </Cell>
  );
}

function DirtyCell({ status }: { status: WorktreeStatusPayload["status"] }) {
  const locale = useLocale();

  if (status.dirty_files == null) {
    return (
      <Cell field="dirty" label={m.workspace_dirty({}, { locale })} unknown>
        —
      </Cell>
    );
  }
  if (status.dirty_files === 0) {
    return (
      <Cell field="dirty" label={m.workspace_dirty({}, { locale })} tone="neutral">
        <span className="font-normal text-muted-foreground">
          {m.workspace_clean({}, { locale })}
        </span>
      </Cell>
    );
  }
  const hasCounts = status.insertions != null || status.deletions != null;
  return (
    <Cell field="dirty" label={m.workspace_dirty({}, { locale })} tone="warning">
      {hasCounts ? (
        <WorktreeDirtySignal deletions={status.deletions} dirty insertions={status.insertions} />
      ) : (
        <span>{m.workspace_uncommitted({}, { locale })}</span>
      )}
      <span dir="ltr" className="text-eyebrow text-subtle">
        {isSingular(status.dirty_files, locale)
          ? m.workspace_dirty_files_count_one({ count: status.dirty_files }, { locale })
          : m.workspace_dirty_files_count_other({ count: status.dirty_files }, { locale })}
      </span>
    </Cell>
  );
}

function PrCell({
  forge,
  forgeStatus,
  staleLabel,
}: {
  forge: WorktreeForgeCapabilities;
  forgeStatus: WorktreeStatusPayload["forge"] | undefined;
  staleLabel?: string;
}) {
  const locale = useLocale();

  const label = forge.request_noun;
  if (!forgeStatus?.pr_state) {
    return (
      <Cell field="pr" label={label} unknown>
        —
      </Cell>
    );
  }
  const number = forgeStatus.pr_number == null ? "" : `#${forgeStatus.pr_number}`;
  if (forgeStatus.merged === true) {
    return (
      <Cell field="pr" label={label} tone="success">
        <GitMergeIcon aria-hidden="true" className="size-3.5" />
        <span>{m.workspace_merged_on_provider({ provider: forge.provider }, { locale })}</span>
        {number ? (
          <span dir="ltr" className="text-eyebrow text-subtle">
            {number}
          </span>
        ) : null}
        {staleLabel ? (
          <span className="text-form-hint text-subtle">
            {m.workspace_as_of_stale_label_9({ stale_label: staleLabel }, { locale })}
          </span>
        ) : null}
      </Cell>
    );
  }
  return (
    <Cell field="pr" label={label} tone={forgeStatus.pr_state === "closed" ? "neutral" : undefined}>
      {number ? (
        <Pill mono size="xs" tone={forgeStatus.pr_state === "open" ? "info" : "neutral"}>
          {`${label} ${number}`}
        </Pill>
      ) : null}
      <span className="text-muted-foreground">{forgeStatus.pr_state}</span>
      {staleLabel ? (
        <span className="text-form-hint text-subtle">
          {m.workspace_as_of_stale_label_9({ stale_label: staleLabel }, { locale })}
        </span>
      ) : null}
    </Cell>
  );
}

/**
 * Five git facts, and only what was actually read.
 *
 * A fact nobody could read renders as an em-dash rather than a zero, ahead and
 * behind appear only against a known upstream, and the whole strip loses its PR
 * cell when no forge serves the remote. The read-failure cell exists only when
 * a read actually failed — and when it does, it is the reason every exit action
 * is blocked.
 */
export function WorktreeStatusStrip({
  status,
  forgeStatus,
  forge,
  staleLabel,
}: WorktreeStatusStripProps) {
  const locale = useLocale();

  const showAheadBehind = status.has_upstream === true;
  const aheadBehindUnknown = status.ahead == null && status.behind == null;

  return (
    <dl
      className="@container/status flex flex-wrap items-center overflow-hidden rounded-lg bg-card shadow-card"
      data-slot="worktree-status-strip"
    >
      <BranchCell status={status} />
      <DirtyCell status={status} />
      {showAheadBehind ? (
        aheadBehindUnknown ? (
          <Cell field="ahead-behind" label={m.workspace_ahead_behind({}, { locale })} unknown>
            —
          </Cell>
        ) : (
          <Cell
            field="ahead-behind"
            label={m.workspace_ahead_behind({}, { locale })}
            tone={(status.behind ?? 0) > 0 ? "warning" : undefined}
          >
            <WorktreeAheadBehindSignal ahead={status.ahead} behind={status.behind} />
            {staleLabel ? (
              <span className="text-form-hint text-subtle">
                {m.workspace_as_of_stale_label_9({ stale_label: staleLabel }, { locale })}
              </span>
            ) : null}
          </Cell>
        )
      ) : null}
      {forge ? (
        <PrCell forge={forge} forgeStatus={forgeStatus ?? null} staleLabel={staleLabel} />
      ) : null}
      {status.read_error ? (
        <div
          aria-live="polite"
          className="flex min-w-0 flex-col gap-1 border-s border-line-soft px-3.5 py-2.5 @max-sm/status:w-full @max-sm/status:border-t @max-sm/status:border-s-0"
          data-field="status"
          data-slot="worktree-status-cell"
          data-tone="destructive"
          role="status"
        >
          <dt>
            <Eyebrow>{m.workspace_status({}, { locale })}</Eyebrow>
          </dt>
          <dd
            className="flex min-h-4.5 flex-wrap items-center wrap-anywhere gap-1.5 text-small-body font-medium text-destructive"
            data-slot="worktree-status-value"
          >
            <CircleAlertIcon aria-hidden="true" className="size-3.5" />
            <span>{m.workspace_read_failed({}, { locale })}</span>
            <span className="text-form-hint wrap-anywhere text-subtle">{status.read_error}</span>
          </dd>
        </div>
      ) : null}
    </dl>
  );
}
