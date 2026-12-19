import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { WorktreeExitProgress } from "./worktree-exit-progress";
import type { WorktreeDetailModel } from "../hooks/use-worktree-detail-context";

/**
 * The single desktop-level report for a detached exit operation.
 *
 * It deliberately lives outside the detail dialog: closing that dialog cannot
 * hide or cancel daemon work that continues independently of the HTTP request.
 */
export function WorktreeExitProgressSurface({ model }: { model: WorktreeDetailModel }) {
  const locale = useLocale();

  if (!model.progress) return null;

  return (
    <aside
      aria-label={m.workspace_worktree_exit_progress({}, { locale })}
      className="fixed end-4 bottom-4 z-50 max-h-[calc(100dvh-2rem)] w-md max-w-[calc(100dvw-2rem)] overflow-y-auto overscroll-contain rounded-lg bg-popover p-3 shadow-pop"
      data-slot="worktree-exit-progress-surface"
    >
      <WorktreeExitProgress
        forgeProvider={model.ladder?.forge?.provider}
        onCancel={model.onCancelProgress}
        onCta={model.onProgressCta}
        onDismiss={model.onDismissProgress}
        progress={model.progress}
      />
    </aside>
  );
}
