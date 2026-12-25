import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  dialogShellClass,
  Spinner,
} from "@compozy/ui";

import type { WorktreeDetailModel } from "../hooks/use-worktree-detail-context";
import { WorktreeCommitDialog } from "./worktree-commit-dialog";
import { WorktreeDetailHeader } from "./worktree-detail-header";
import { WorktreeExitControl } from "./worktree-exit-control";
import { WorktreeMergedEvidence } from "./worktree-merged-evidence";
import { WorktreePrDialog } from "./worktree-pr-dialog";
import { WorktreeStatusStrip } from "./worktree-status-strip";
import { WorktreeSubmoduleNotice } from "./worktree-submodule-notice";

interface WorktreeDetailDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  model: WorktreeDetailModel;
}

function WorktreeDetailReady({
  model,
  worktree,
}: {
  model: WorktreeDetailModel;
  worktree: NonNullable<WorktreeDetailModel["worktree"]>;
}) {
  const { ladder } = model;
  const emptySubmodules = worktree.empty_submodules ?? [];
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <WorktreeDetailHeader
        onRemove={model.onRemove}
        sessionTitle={model.sessionTitle}
        worktree={worktree}
      />
      {emptySubmodules.length > 0 ? <WorktreeSubmoduleNotice folders={emptySubmodules} /> : null}
      {model.status ? (
        <WorktreeStatusStrip
          forge={ladder?.forge}
          forgeStatus={model.forgeStatus}
          staleLabel={model.staleLabel}
          status={model.status}
        />
      ) : null}
      {ladder ? (
        <WorktreeExitControl
          isRunning={model.isRunning}
          ladder={ladder}
          onAction={model.onAction}
        />
      ) : null}
      {ladder ? (
        <WorktreeMergedEvidence
          cleanup={ladder.cleanup}
          onCleanUp={model.onCleanUp}
          staleLabel={model.staleLabel}
        />
      ) : null}
    </div>
  );
}

function WorktreeDetailError({ model }: { model: WorktreeDetailModel }) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-3 px-5 py-4">
      <Alert variant="destructive">
        <AlertDescription className="wrap-anywhere">
          {model.error || m.workspace_worktree_details_could_not_be_loaded({}, { locale })}
        </AlertDescription>
      </Alert>
      {model.retry ? (
        <Button onClick={model.retry} size="sm" variant="secondary">
          {m.workspace_retry({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function WorktreeDetailBody({ model }: { model: WorktreeDetailModel }) {
  const locale = useLocale();

  if (model.state === "ready" && model.worktree) {
    return <WorktreeDetailReady model={model} worktree={model.worktree} />;
  }
  if (model.state === "loading") {
    return (
      <div className="flex items-center justify-center px-5 py-8">
        <Spinner className="size-4" />
      </div>
    );
  }
  if (model.state === "error") return <WorktreeDetailError model={model} />;
  return (
    <div className="px-5 py-4 text-small-body text-subtle">
      {m.workspace_this_worktree_is_no_longer_available({}, { locale })}
    </div>
  );
}

/**
 * The worktree context: what this checkout is, what git says about it, and the
 * one assisted way out of it.
 *
 * The exit control lives here and only here — the session header carries the
 * binding chip alone, because a session row already carries enough density.
 */
export function WorktreeDetailDialog({ open, onOpenChange, model }: WorktreeDetailDialogProps) {
  const locale = useLocale();

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className={`${dialogShellClass("sm")} auto-rows-max overflow-y-auto overscroll-contain wrap-anywhere`}
        data-slot="worktree-detail-dialog"
        unframed
      >
        <DialogTitle className="sr-only">
          {model.worktree
            ? m.workspace_name_worktree_details({ name: model.worktree.name }, { locale })
            : m.workspace_worktree_details({}, { locale })}
        </DialogTitle>
        <WorktreeDetailBody model={model} />
      </DialogContent>
      {model.commitDialog ? <WorktreeCommitDialog {...model.commitDialog} /> : null}
      {model.prDialog ? <WorktreePrDialog {...model.prDialog} /> : null}
    </Dialog>
  );
}
