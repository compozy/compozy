import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Icon, Pill, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";
import { Tag } from "@compozy/ui/icons";

import { useLabelFit } from "../../hooks/use-label-fit";
import { orderAssignedLabels } from "../../lib/session-labels-model";
import type { SessionLabelGroupPayload, SessionLabelPayload } from "../../lib/session-labels-types";

function InlineCount({ count }: { count: number }) {
  return <span className="shrink-0 tabular-nums text-subtle">+{count}</span>;
}

function LabelPill({ label, inline }: { label: SessionLabelPayload; inline: boolean }) {
  return (
    <Pill
      form="hollow"
      size={inline ? "xs" : "sm"}
      className={cn("text-fg-2", inline ? "gap-1" : "min-w-0 shrink")}
    >
      <Pill.Dot color={label.color} />
      <span className={cn("truncate", inline && "max-w-32")}>{label.name}</span>
    </Pill>
  );
}

export interface SessionLabelMarksProps {
  sessionId: string;
  computerId?: string;
  labels: readonly SessionLabelPayload[];
  groups?: readonly SessionLabelGroupPayload[];
  editable?: boolean;
  pickerOpen?: boolean;
  layout?: "inline" | "board";
  sectionKey?: string | null;
  onOpenPicker?: (trigger: HTMLButtonElement) => void;
  testIdPrefix?: string;
}

function formatAssignedLabelNames(
  ordered: readonly SessionLabelPayload[],
  groups: readonly SessionLabelGroupPayload[],
  locale: Locale = getLocale()
) {
  const groupNames = new Map(groups.map(group => [group.id, group.name]));
  return ordered.map(label =>
    [
      label.group_id ? groupNames.get(label.group_id) : "",
      label.name,
      label.archived ? m.session_labels_archived({}, { locale }) : "",
    ]
      .filter(Boolean)
      .join(", ")
  );
}

function SessionLabelMarksList({
  displayed,
  more,
  inline,
  limit,
}: {
  displayed: readonly SessionLabelPayload[];
  more: number;
  inline: boolean;
  limit: number;
}) {
  if (limit === 0) {
    return <Icon as={Tag} size="lg" aria-hidden="true" />;
  }
  return (
    <>
      {displayed.map(label => (
        <LabelPill key={label.id} label={label} inline={inline} />
      ))}
      {more > 0 ? (
        inline ? (
          <InlineCount count={more} />
        ) : (
          <Pill size="sm" className="shrink-0 tabular-nums">
            +{more}
          </Pill>
        )
      ) : null}
    </>
  );
}

/**
 * Responsive label marks for a top-level session row (`layout="inline"`, Q16) or Kanban card
 * (`layout="board"`). Never rendered on descendants or subagent rows.
 */
export function SessionLabelMarks({
  sessionId,
  computerId,
  labels,
  groups = [],
  editable = true,
  pickerOpen = false,
  layout = "inline",
  sectionKey,
  onOpenPicker,
  testIdPrefix = "session-labels",
}: SessionLabelMarksProps) {
  const locale = useLocale();

  const ordered = orderAssignedLabels(labels, groups);
  const inline = layout === "inline";
  const { container, samples, limit, compactAgent } = useLabelFit(layout, ordered.length);
  const [peek, setPeek] = useState(false);

  if (ordered.length === 0) return null;

  const displayed = ordered.slice(0, limit);
  const names = formatAssignedLabelNames(ordered, groups, locale);
  const more = ordered.length - displayed.length;
  const enabled = editable && onOpenPicker !== undefined;

  return (
    <span
      ref={container}
      data-compact-agent={compactAgent || undefined}
      data-slot="session-label-marks"
      className={cn(
        "pointer-events-none relative z-10 flex min-w-0 items-center",
        inline ? "min-w-5 flex-[1_0_1.25rem] justify-end" : "w-full"
      )}
    >
      {inline ? (
        <span
          ref={samples}
          aria-hidden="true"
          className="invisible absolute inset-0 flex gap-1 overflow-hidden"
        >
          <InlineCount count={Math.max(1, ordered.length - 1)} />
          {ordered.slice(0, 4).map((label, index) => (
            <LabelPill key={index} label={label} inline />
          ))}
        </span>
      ) : null}
      <Tooltip open={peek && !pickerOpen} onOpenChange={setPeek}>
        <TooltipTrigger
          closeOnClick={enabled}
          render={
            <button
              type="button"
              id={
                sectionKey
                  ? `session-label-marks-${sessionId}-${encodeURIComponent(sectionKey)}`
                  : `session-label-marks-${sessionId}`
              }
              data-computer-id={computerId}
              data-label-owner={sessionId}
              data-testid={`${testIdPrefix}-marks-${sessionId}`}
              aria-haspopup={enabled ? "dialog" : undefined}
              aria-label={
                (enabled
                  ? m.session_labels_edit_labels({}, { locale })
                  : m.session_labels_labels({}, { locale })) + names.join(", ")
              }
              onClick={event => {
                event.stopPropagation();
                if (enabled) {
                  setPeek(false);
                  onOpenPicker(event.currentTarget);
                } else {
                  setPeek(true);
                }
              }}
              className={cn(
                "pointer-events-auto flex min-w-6 max-w-full items-center justify-center gap-1 rounded-md text-muted-foreground focus-visible:shadow-focus-ring focus-visible:outline-none",
                inline && "-my-1 min-h-6 min-w-5",
                enabled && "cursor-pointer hover:bg-hover hover:text-fg"
              )}
            />
          }
        >
          <SessionLabelMarksList displayed={displayed} inline={inline} limit={limit} more={more} />
        </TooltipTrigger>
        <TooltipContent className="flex max-h-60 max-w-72 flex-col items-start gap-1 overflow-auto whitespace-normal wrap-anywhere">
          {ordered.map((label, index) => (
            <span className="flex items-center gap-2" key={label.id}>
              <Pill.Dot color={label.color} />
              {names[index]}
            </span>
          ))}
        </TooltipContent>
      </Tooltip>
    </span>
  );
}
