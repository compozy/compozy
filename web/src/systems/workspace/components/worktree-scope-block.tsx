import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { FilesIcon } from "@compozy/ui/icons";

import { Disclosure, Eyebrow } from "@compozy/ui";

import { commitScopeTotal } from "../lib/worktree-exit-ladder";
import type { WorktreeExitCommitScope } from "../types";
import { WorktreeDirtySignal } from "./worktree-signal-parts";

interface WorktreeScopeBlockProps {
  scope: WorktreeExitCommitScope;
}

/**
 * What a commit would actually stage.
 *
 * Untracked additions are listed by name rather than counted, because "3 files"
 * hides which three a stage-all is about to capture. When the daemon bounded
 * that list, the block says so instead of implying it is complete.
 */
export function WorktreeScopeBlock({ scope }: WorktreeScopeBlockProps) {
  const locale = useLocale();

  const total = commitScopeTotal(scope);
  const untracked = scope.untracked_files ?? [];

  return (
    <section
      className="min-w-0 shrink-0 overflow-hidden rounded-lg bg-card shadow-card"
      data-slot="worktree-scope-block"
      data-truncated={scope.untracked_truncated ? "" : undefined}
    >
      <header
        className="flex min-h-9 flex-wrap items-center gap-2 border-b border-line-soft px-3 text-small-body font-medium text-fg tabular-nums [&_svg]:size-3.5 [&_svg]:text-muted-foreground"
        data-slot="worktree-scope-head"
      >
        <FilesIcon aria-hidden="true" />
        {m.workspace_changed_files({}, { locale })}
        <span className="text-form-label text-muted-foreground">{total}</span>
        <span className="ms-auto">
          <WorktreeDirtySignal deletions={scope.deletions} dirty insertions={scope.insertions} />
        </span>
      </header>
      {untracked.length > 0 ? (
        <Disclosure
          defaultOpen
          label={
            <>
              <Eyebrow>{m.workspace_untracked_additions({}, { locale })}</Eyebrow>
              <span className="ms-auto text-form-hint text-muted-foreground tabular-nums">
                {scope.untracked_total}
              </span>
            </>
          }
          triggerProps={{
            "data-slot": "worktree-scope-untracked-trigger",
            className:
              "min-h-8 w-full rounded-none px-3 hover:bg-surface-2 focus-visible:shadow-focus-inset max-[760px]:min-h-button-cta-lg",
          }}
          contentProps={{ className: "pt-0" }}
        >
          <ul className="px-3 pb-2" data-slot="worktree-scope-list">
            {untracked.map(path => (
              <li
                className="py-0.5 font-mono text-mono-id leading-normal whitespace-pre-wrap wrap-anywhere text-fg"
                dir="ltr"
                key={path}
              >
                {path}
              </li>
            ))}
          </ul>
        </Disclosure>
      ) : null}
      {scope.untracked_truncated ? (
        <p
          className="border-t border-line-soft px-3 py-2 text-form-hint text-muted-foreground tabular-nums"
          data-slot="worktree-scope-truncation"
        >
          {m.workspace_showing({}, { locale })}
          {untracked.length}
          {m.workspace_of({}, { locale })}
          {scope.untracked_total}
          {m.workspace_untracked_additions_9({}, { locale })}
        </p>
      ) : null}
    </section>
  );
}
