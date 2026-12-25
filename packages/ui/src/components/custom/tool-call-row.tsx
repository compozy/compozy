"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { cn } from "../../lib/utils";
import {
  ToolCallRowBadge,
  ToolCallRowBody,
  ToolCallRowHeader,
  ToolCallRowLine,
  ToolCallRowStatic,
} from "./tool-call-row-parts";
import { ToolCallRowSection, type ToolCallRowSectionProps } from "./tool-call-row-section";

/**
 * `absorbed` is a failure the turn kept going past (subtle ×, the word carries
 * it); `stopped` is the call that was running when the operator stopped the turn
 * (no glyph — the word carries it). Both stay in the settled ink; only `failed`
 * earns the danger hue. `declined` is a call that a person, a policy or a rule
 * denied (neutral badge), and `timed_out` is a call whose approval expired
 * (warning badge). Neither is a failure.
 */
export type ToolCallStatus =
  | "pending"
  | "running"
  | "failed"
  | "absorbed"
  | "stopped"
  | "declined"
  | "timed_out"
  | "success"
  | "empty";

export type ToolCallIconComponent = React.ComponentType<{
  className?: string;
}>;

export interface ToolCallRowProps extends Omit<React.ComponentProps<"div">, "title"> {
  toolName: React.ReactNode;
  /** The object of the verb, truncated after it (command, path, pattern…). */
  preview?: React.ReactNode;
  /**
   * How the object reads: `chip` is a mono pill for paths and commands, `code`
   * bare mono, `text` plain sans (prose objects, error lines). Defaults to `code`.
   */
  previewVariant?: "chip" | "code" | "text";
  status: ToolCallStatus;
  /**
   * `card` frames the opened body on the code wash; `plain` leaves it unframed
   * for a body that brings its own frame (a diff card). Defaults to `card`.
   */
  bodyVariant?: "card" | "plain";
  /** Kind glyph in the leading well; `null` drops the well (rows on a group rail). */
  icon?: ToolCallIconComponent | React.ReactNode | null;
  errorMessage?: React.ReactNode;
  /** Per-file diff stat (+a −d) rendered between the text and the trailing glyphs. */
  stat?: React.ReactNode;
  /** Accessible description for `stat`, for example "28 additions, 104 deletions". */
  statLabel?: string;
  /**
   * Meta badges between the text and the status, such as an exit code or a
   * server name. Compose `ToolCallRow.Badge` to keep one 18px height. The
   * badges describe the row trigger.
   */
  badges?: React.ReactNode;
  /** Trailing affordances rendered beside chevron/status (e.g. copy). */
  actions?: React.ReactNode;
  expanded?: boolean;
  defaultExpanded?: boolean;
  onExpandedChange?: (expanded: boolean) => void;
  children?: React.ReactNode;
}

function ToolCallRowInput(props: ToolCallRowSectionProps) {
  const locale = useLocale();
  return <ToolCallRowSection slot="input" label={m.ui_controls_input({}, { locale })} {...props} />;
}

function ToolCallRowOutput(props: ToolCallRowSectionProps) {
  const locale = useLocale();
  return (
    <ToolCallRowSection slot="output" label={m.ui_controls_output({}, { locale })} {...props} />
  );
}

/**
 * `ToolCallRow` renders one tool call as a single ~24px line —
 * `[icon well] [verb] [object] [diff stat] [badges] [status] [chevron]` — that
 * expands an inline body card (input/output) on click or Enter/Space. A row
 * with no body and no error is static: no trigger and no chevron.
 * Calm-transcript grammar: the verb rests in the subtle ink with its object as
 * a mono chip, copy surfaces on hover, success carries no glyph, and row text
 * never changes color on failure — status lives in the trailing cluster alone
 * (red ×, grey ×, grey spinner, or the declined and timed-out badges).
 */
function ToolCallRowInner({
  toolName,
  preview,
  previewVariant = "code",
  bodyVariant = "card",
  status,
  icon,
  errorMessage,
  stat,
  statLabel,
  badges,
  actions,
  expanded,
  defaultExpanded = false,
  onExpandedChange,
  children,
  className,
  ...props
}: ToolCallRowProps) {
  const [localExpanded, setLocalExpanded] = React.useState(defaultExpanded);
  const toolNameId = React.useId();
  const isExpanded = expanded ?? localExpanded;
  const expandable = Boolean(errorMessage) || React.Children.toArray(children).length > 0;

  const toggle = () => {
    if (!expandable) return;
    if (expanded === undefined) {
      setLocalExpanded(!isExpanded);
    }
    onExpandedChange?.(!isExpanded);
  };

  const describedBy = [
    preview ? `${toolNameId}-preview` : undefined,
    badges ? `${toolNameId}-badges` : undefined,
  ]
    .filter(Boolean)
    .join(" ");

  const line = (
    <ToolCallRowLine
      actions={actions}
      badges={badges}
      expandable={expandable}
      icon={icon}
      isExpanded={isExpanded}
      preview={preview}
      previewVariant={previewVariant}
      stat={stat}
      status={status}
      toolName={toolName}
      toolNameId={toolNameId}
    />
  );

  return (
    <div
      data-slot="tool-call-row"
      data-status={status}
      data-expanded={expandable ? String(isExpanded) : undefined}
      className={cn("group/tool-row min-w-0", className)}
      {...props}
    >
      {expandable ? (
        <ToolCallRowHeader
          isExpanded={isExpanded}
          onToggle={toggle}
          plainName={typeof toolName === "string" ? toolName : undefined}
          describedBy={describedBy || undefined}
          statLabel={stat ? statLabel : undefined}
          status={status}
          toolNameId={toolNameId}
        >
          {line}
        </ToolCallRowHeader>
      ) : (
        <ToolCallRowStatic>{line}</ToolCallRowStatic>
      )}
      {expandable && isExpanded ? (
        <ToolCallRowBody
          id={`${toolNameId}-details`}
          errorMessage={errorMessage}
          status={status}
          variant={bodyVariant}
        >
          {children}
        </ToolCallRowBody>
      ) : null}
    </div>
  );
}

const ToolCallRow = Object.assign(ToolCallRowInner, {
  Input: ToolCallRowInput,
  Output: ToolCallRowOutput,
  Badge: ToolCallRowBadge,
});

export { ToolCallRow };
export type { ToolCallRowSectionProps } from "./tool-call-row-section";
