import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlertIcon, GitMergeIcon, ShieldCheckIcon } from "@compozy/ui/icons";

import { Button, cn } from "@compozy/ui";

import type { WorktreeExitCleanupEvidence } from "../types";

interface WorktreeMergedEvidenceProps {
  cleanup: WorktreeExitCleanupEvidence;
  onCleanUp?: () => void;
  staleLabel?: string;
}

type EvidenceTone = "success" | "info" | "warning" | "neutral";

const ROW_TONE_CLASS: Record<EvidenceTone, string | undefined> = {
  success: "text-fg",
  info: "text-muted-foreground",
  warning: "text-muted-foreground",
  neutral: undefined,
};

const ICON_TONE_CLASS: Record<EvidenceTone, string | undefined> = {
  success: "text-success",
  info: "text-info",
  warning: "text-warning",
  neutral: undefined,
};

function evidenceTone(cleanup: WorktreeExitCleanupEvidence): EvidenceTone {
  if (cleanup.blocker) return "warning";
  if (cleanup.downgraded) return "info";
  return cleanup.safe ? "success" : "neutral";
}

/** Presence-only data attribute: `""` when set, omitted otherwise. */
function flagAttr(value: unknown): "" | undefined {
  return value ? "" : undefined;
}

function evidenceDataAttrs(cleanup: WorktreeExitCleanupEvidence, tone: EvidenceTone) {
  return {
    "data-blocked": flagAttr(cleanup.blocker),
    "data-downgraded": flagAttr(cleanup.downgraded),
    "data-forge-state": cleanup.forge_state,
    "data-safe": flagAttr(cleanup.safe),
    "data-stale": flagAttr(cleanup.stale),
    "data-slot": "worktree-merged-evidence",
    "data-testid": "worktree-merged-evidence",
    "data-source": cleanup.source,
    "data-tone": tone,
  };
}

function EvidenceIcon({ cleanup }: { cleanup: WorktreeExitCleanupEvidence }) {
  if (cleanup.blocker) return <CircleAlertIcon aria-hidden="true" />;
  if (cleanup.forge_state) return <GitMergeIcon aria-hidden="true" />;
  return <ShieldCheckIcon aria-hidden="true" />;
}

function EvidenceText({
  cleanup,
  staleLabel,
}: {
  cleanup: WorktreeExitCleanupEvidence;
  staleLabel?: string;
}) {
  const locale = useLocale();

  return (
    <span className="min-w-0 grow basis-40 wrap-anywhere rtl:text-right rtl:[unicode-bidi:plaintext]">
      {cleanup.summary ?? cleanup.forge_state}
      {cleanup.stale && staleLabel ? (
        <span className="text-form-hint text-subtle">
          {m.workspace_as_of_stale_label({ stale_label: staleLabel }, { locale })}
        </span>
      ) : null}
      {cleanup.blocker ? (
        <span
          className="mt-px block text-form-hint text-subtle rtl:[unicode-bidi:plaintext]"
          data-slot="worktree-cleanup-blocker"
        >
          {cleanup.blocker}
        </span>
      ) : null}
    </span>
  );
}

/**
 * Why this worktree is — or is not — safe to clean up.
 *
 * The evidence and its blocker are the daemon's; this row states them and lets
 * the operator act only when the daemon says it is safe. A blocker suppresses
 * the action entirely rather than disabling it, so nothing dangles as a control
 * that will never work. A downgraded verdict reads as information, not alarm:
 * the branch still exists on the remote, which is a fact, not a failure.
 */
export function WorktreeMergedEvidence({
  cleanup,
  onCleanUp,
  staleLabel,
}: WorktreeMergedEvidenceProps) {
  const locale = useLocale();

  if (!cleanup.summary && !cleanup.blocker && !cleanup.forge_state) return null;

  const tone = evidenceTone(cleanup);
  const canCleanUp = cleanup.safe && !cleanup.blocker && onCleanUp;

  return (
    <div
      className={cn(
        "flex flex-wrap items-center gap-2.5 rounded-lg bg-card px-3.5 py-2.5 text-small-body shadow-card",
        ROW_TONE_CLASS[tone]
      )}
      {...evidenceDataAttrs(cleanup, tone)}
    >
      <span
        className={cn(
          "grid size-4 shrink-0 place-items-center [&_svg]:size-3.5",
          ICON_TONE_CLASS[tone]
        )}
      >
        <EvidenceIcon cleanup={cleanup} />
      </span>
      <EvidenceText cleanup={cleanup} staleLabel={staleLabel} />
      {canCleanUp ? (
        <Button onClick={onCleanUp} size="sm" type="button" variant="secondary">
          {m.workspace_clean_up({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
