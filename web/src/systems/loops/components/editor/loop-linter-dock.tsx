import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { AlertCircle, AlertTriangle, Check, ChevronDown, Search } from "@compozy/ui/icons";

import { Button, cn, Eyebrow, Pill, Spinner } from "@compozy/ui";

import { withOccurrenceKeys } from "@/lib/occurrence-keys";

import {
  isBlockingIssue,
  lintDockCounters,
  type LoopLintDockCounters,
  type LoopLintState,
} from "../../lib/loop-editor-lint";
import type { LoopValidationIssue } from "../../types";
import { DOCK_BAR_CLASS, DOCK_CLASS } from "./loop-editor-chrome-parts";

interface LoopLinterDockProps {
  lint: LoopLintState;
  /** True when the last (passive or manual) validate could not reach CompozyOS. */
  validateFailed: boolean;
  onReveal: (nodeId: string) => void;

  collapsed?: boolean;
  onToggleCollapsed?: () => void;
}

export function LoopLinterDock({
  lint,
  validateFailed,
  onReveal,
  collapsed: collapsedProp,
  onToggleCollapsed,
}: LoopLinterDockProps) {
  const locale = useLocale();

  const [localCollapsed, setLocalCollapsed] = useState(true);
  const collapsed = collapsedProp ?? localCollapsed;
  const toggleCollapsed = onToggleCollapsed ?? (() => setLocalCollapsed(value => !value));
  const counters = lintDockCounters(lint, validateFailed);

  return (
    <div className={DOCK_CLASS} data-testid="loop-linter-dock">
      <button
        type="button"
        onClick={toggleCollapsed}
        className={DOCK_BAR_CLASS}
        aria-expanded={!collapsed}
        data-testid="loop-linter-toggle"
      >
        <Eyebrow className="text-subtle">{m.loops_validation({}, { locale })}</Eyebrow>
        <LinterDockCounterPills counters={counters} />
        <ChevronDown
          aria-hidden="true"
          className={cn(
            "ms-auto size-4 shrink-0 text-muted-foreground app-motion-safe:transition-transform",
            collapsed && "-rotate-90"
          )}
        />
      </button>
      {collapsed ? null : (
        <div className="min-h-0 overflow-y-auto pb-2">
          <LinterDockBody issues={lint.issues} onReveal={onReveal} state={counters.state} />
        </div>
      )}
    </div>
  );
}

function LinterDockCounterPills({ counters }: { counters: LoopLintDockCounters }) {
  const locale = useLocale();

  return (
    <>
      {counters.state === "pending" ? (
        <Pill size="xs" tone="neutral" data-testid="loop-linter-count">
          {m.loops_checking({}, { locale })}
        </Pill>
      ) : null}
      {counters.state === "unavailable" ? (
        <Pill size="xs" tone="destructive" data-testid="loop-linter-count">
          {m.loops_unavailable({}, { locale })}
        </Pill>
      ) : null}
      {counters.errors !== undefined ? (
        <Pill size="xs" tone="destructive" data-testid="loop-linter-error-count">
          {counters.errors} {m.loops_error({}, { locale })}
          {counters.errors === 1 ? "" : "s"}
        </Pill>
      ) : null}
      {counters.warnings !== undefined ? (
        <Pill size="xs" tone="warning" data-testid="loop-linter-warning-count">
          {counters.warnings} {m.loops_warning({}, { locale })}
          {counters.warnings === 1 ? "" : "s"}
        </Pill>
      ) : null}
    </>
  );
}

function LinterDockBody({
  state,
  issues,
  onReveal,
}: {
  state: LoopLintDockCounters["state"];
  issues: readonly LoopValidationIssue[];
  onReveal: (nodeId: string) => void;
}) {
  const locale = useLocale();

  if (state === "unavailable") {
    return (
      <p
        className="flex items-center gap-2 px-4 py-3 text-small-body text-destructive"
        data-testid="loop-linter-unavailable"
      >
        <AlertCircle aria-hidden="true" className="size-4" />
        {m.loops_couldnt_check_this_loop_click_validate_to_try({}, { locale })}
      </p>
    );
  }
  if (state === "pending") {
    return (
      <p className="flex items-center gap-2 px-4 py-3 text-small-body text-subtle">
        <Spinner aria-hidden="true" className="size-4" />
        {m.loops_checking({}, { locale })}
      </p>
    );
  }
  if (state === "clean") {
    return (
      <p className="flex items-center gap-2 px-4 py-3 text-small-body text-success">
        <Check aria-hidden="true" className="size-4" />
        {m.loops_no_problems_found_ready_to_publish({}, { locale })}
      </p>
    );
  }
  return withOccurrenceKeys(
    issues,
    issue =>
      `${issue.node_id ?? ""}\u0000${issue.code}\u0000${issue.severity}\u0000${issue.message}`
  ).map(({ item: issue, key }) => <IssueRow key={key} issue={issue} onReveal={onReveal} />);
}

function IssueRow({
  issue,
  onReveal,
}: {
  issue: LoopValidationIssue;
  onReveal: (nodeId: string) => void;
}) {
  const locale = useLocale();

  const blocking = isBlockingIssue(issue);
  return (
    <div
      className="flex items-start gap-3 border-t border-line-soft px-4 py-2"
      data-testid="loop-linter-issue"
      data-severity={blocking ? "error" : "warning"}
    >
      {blocking ? (
        <AlertCircle aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-destructive" />
      ) : (
        <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warning" />
      )}
      <div className="min-w-0 flex-1 wrap-anywhere">
        <p className="text-small-body leading-snug text-fg">
          <span className="font-medium text-fg-strong">
            {issue.node_id || m.loops_whole_loop({}, { locale })}
          </span>{" "}
          · {issue.message}
        </p>
        <p className="mt-0.5 text-form-hint text-subtle" title={issue.code}>
          {blocking
            ? m.loops_must_be_fixed_before_publishing({}, { locale })
            : m.loops_wont_block_publishing({}, { locale })}
        </p>
      </div>
      {issue.node_id ? (
        <Button
          type="button"
          variant="quiet"
          size="xs"
          onClick={() => onReveal(issue.node_id!)}
          className="shrink-0"
          data-testid="loop-linter-reveal"
        >
          <Search aria-hidden="true" data-icon="inline-start" />
          {m.loops_show_step({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
