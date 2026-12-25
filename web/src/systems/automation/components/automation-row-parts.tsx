import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert, Lock, MoreHorizontal, SkipForward } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  MenuTreeItems,
  Pill,
  Time,
  cn,
} from "@compozy/ui";

import { automationLastRunMeta, describeFailurePause } from "../lib/automation-formatters";
import { automationMenuNodes } from "../lib/automation-menu";
import { automationReadStatusBadge } from "../lib/automation-read-status";
import { AUTOMATION_START_ICON } from "../lib/automation-start-icon";
import type { AutomationSentence } from "../lib/automation-sentence";
import type { AutomationStart, AutomationView } from "../lib/automation-view";

/** Kind glyph for the icon well: `clock-3` schedule · `radio` event · `webhook` link. */
export function AutomationStartGlyph({
  start,
  className,
  ...props
}: { start: AutomationStart } & ComponentProps<"svg">) {
  const Glyph = AUTOMATION_START_ICON[start];
  return (
    <Glyph aria-hidden="true" className={cn("size-4", className)} data-start={start} {...props} />
  );
}

/** Sentence with the glue muted and the varying parts one step stronger. */
export function AutomationSentenceText({
  sentence,
  className,
  ...props
}: { sentence: AutomationSentence } & ComponentProps<"span">) {
  return (
    <span className={className} {...props}>
      {sentence.map((segment, index) =>
        segment.emphasis ? (
          <em
            className={cn(
              "text-fg-2 not-italic",
              segment.missing && "border-b border-dashed border-warning text-warning"
            )}
            key={`${index}-${segment.text}`}
          >
            {segment.text}
          </em>
        ) : (
          <span key={`${index}-${segment.text}`}>{segment.text}</span>
        )
      )}
    </span>
  );
}

/** Exception-only badges: hollow "Retired" / "Off", per-job read status, and config/package lock. */
export function AutomationBadges({
  view,
}: {
  view: Pick<AutomationView, "enabled" | "source" | "retiredNote" | "lastReadStatus">;
}) {
  const locale = useLocale();

  const readBadge = automationReadStatusBadge(view.lastReadStatus, locale);
  return (
    <>
      {view.retiredNote ? (
        <Pill data-testid="automation-retired-badge" form="hollow" size="xs">
          {m.automation_retired({}, { locale })}
        </Pill>
      ) : view.enabled ? null : (
        <Pill data-testid="automation-off-badge" form="hollow" size="xs">
          {m.automation_off({}, { locale })}
        </Pill>
      )}
      {readBadge ? (
        <Pill data-testid="automation-read-status-badge" size="xs" tone={readBadge.tone}>
          {readBadge.label}
        </Pill>
      ) : null}
      {view.source === "dynamic" ? null : (
        <Pill data-testid="automation-source-badge" size="xs">
          <Lock aria-hidden="true" className="size-3" />
          {view.source === "config"
            ? m.automation_from_config({}, { locale })
            : m.automation_from_package({}, { locale })}
        </Pill>
      )}
    </>
  );
}

/** Last-run truth: danger text + glyph for a failed run, neutral otherwise, nothing if never ran. */
export function AutomationLastRunText({ view }: { view: AutomationView }) {
  const locale = useLocale();

  const meta = automationLastRunMeta(view.lastRun, locale);
  if (!meta) return null;
  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center gap-1",
        meta.tone === "destructive" ? "text-destructive" : "text-subtle"
      )}
      data-testid={`automation-last-run-${view.id}`}
      data-tone={meta.tone}
    >
      {meta.glyph === "fail" ? <CircleAlert aria-hidden="true" className="size-3" /> : null}
      {meta.glyph === "skip" ? <SkipForward aria-hidden="true" className="size-3" /> : null}
      <span className="truncate">
        {view.pausedAfterFailures
          ? describeFailurePause(view.pausedAfterFailures, locale)
          : meta.text}
        {meta.at ? (
          <>
            {" "}
            <Time iso={meta.at} />
          </>
        ) : null}
      </span>
    </span>
  );
}

export function AutomationPublicLinkText({ view }: { view: AutomationView }) {
  const locale = useLocale();

  if (view.start !== "webhook") return null;
  return (
    <span>
      {view.publicLinkLive
        ? m.automation_public_link_live({}, { locale })
        : m.automation_public_link_off({}, { locale })}
    </span>
  );
}

export interface AutomationOverflowHandlers {
  onRunNow: (view: AutomationView) => void;
  onEdit: (view: AutomationView) => void;
  onInspect: (view: AutomationView) => void;
  onDelete: (view: AutomationView) => void;
}

interface AutomationOverflowMenuProps extends AutomationOverflowHandlers {
  view: AutomationView;
  runDisabled: boolean;
  runPending: boolean;
}

/** The row's `…`: the automation menu the detail page's `⋯` also renders. */
export function AutomationOverflowMenu({
  view,
  runDisabled,
  runPending,
  onRunNow,
  onEdit,
  onInspect,
  onDelete,
}: AutomationOverflowMenuProps) {
  const locale = useLocale();

  const nodes = automationMenuNodes(
    view,
    {
      runDisabled,
      runPending,
      onRunNow: () => onRunNow(view),
      onEdit: () => onEdit(view),
      onInspect: () => onInspect(view),
      onDelete: () => onDelete(view),
    },
    {
      runNow: `automation-run-now-${view.id}`,
      edit: `automation-edit-${view.id}`,
      delete: `automation-delete-${view.id}`,
    },
    locale
  );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-haspopup="menu"
            aria-label={m.automation_more_actions_for_name({ name: view.name }, { locale })}
            data-testid={`automation-more-${view.id}`}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <MoreHorizontal aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <MenuTreeItems host="dropdown" nodes={nodes} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
