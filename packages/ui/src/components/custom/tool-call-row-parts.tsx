"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useReducedMotionConfig } from "motion/react";
import * as React from "react";

import { ChevronRight, WrenchIcon } from "../../icons";
import { cn } from "../../lib/utils";
import type { ToolCallIconComponent, ToolCallRowProps, ToolCallStatus } from "./tool-call-row";
import { TOOL_CALL_LABEL } from "./tool-call-label";
import { ToolCallStatusIcon } from "./tool-call-status-icon";

function isIconComponent(value: unknown): value is ToolCallIconComponent {
  if (typeof value === "function") return true;
  if (typeof value === "object" && value !== null && "render" in value) return true;
  return false;
}

function nativeTitle(value: React.ReactNode): string | undefined {
  return typeof value === "string" ? value : undefined;
}

/** Prefer identifier boundaries without adding spaces or invisible characters to copied text. */
function wrapToolIdentifier(name: string): React.ReactNode {
  if (/\s/.test(name)) return name;
  const parts: React.ReactNode[] = [];
  let start = 0;
  for (const separator of name.matchAll(/[_.:/-]+/g)) {
    const end = separator.index + separator[0].length;
    if (end === name.length) break;
    parts.push(name.slice(start, end), <wbr key={end} />);
    start = end;
  }
  if (!start) return name;
  parts.push(name.slice(start));
  return parts;
}

function renderToolCallIcon(icon: ToolCallRowProps["icon"]): React.ReactNode {
  const iconClass =
    "size-3.5 shrink-0 text-faint transition-colors duration-base group-hover/tool-row:text-subtle";
  if (icon === undefined) {
    return <WrenchIcon aria-hidden="true" data-slot="tool-call-row-icon" className={iconClass} />;
  }
  if (isIconComponent(icon)) {
    const IconComp = icon;
    return <IconComp aria-hidden="true" data-slot="tool-call-row-icon" className={iconClass} />;
  }
  return icon;
}

const LINE_CLASS = "min-h-6 gap-1.5 rounded-md px-1 text-small-body";

/** Trailing affordances stay out of the resting read: they surface on hover, focus, or open. */
const REVEAL_CLASS =
  "opacity-0 transition-opacity duration-base ease-out group-hover/tool-row:opacity-100 group-focus-within/tool-row:opacity-100 group-data-[expanded=true]/tool-row:opacity-100 pointer-coarse:opacity-100 motion-reduce:transition-none";

interface ToolCallRowLineProps {
  toolName: React.ReactNode;
  toolNameId: string;
  preview?: React.ReactNode;
  previewVariant: NonNullable<ToolCallRowProps["previewVariant"]>;
  icon: ToolCallRowProps["icon"];
  stat?: React.ReactNode;
  actions?: React.ReactNode;
  status: ToolCallStatus;
  expandable: boolean;
  isExpanded: boolean;
}

function ToolCallRowPreview({
  id,
  preview,
  variant,
  expanded,
}: {
  id: string;
  preview: React.ReactNode;
  variant: ToolCallRowLineProps["previewVariant"];
  expanded: boolean;
}) {
  return (
    <span
      id={id}
      data-slot="tool-call-row-preview"
      data-variant={variant}
      className={cn(
        "min-w-0 max-w-full shrink-[4]",
        expanded ? "line-clamp-3 wrap-anywhere whitespace-normal" : "truncate",
        variant === "chip"
          ? "rounded-xs bg-hover px-1.5 py-px font-mono text-transcript-body text-muted-foreground transition-colors duration-base group-hover/tool-row:text-fg"
          : variant === "code"
            ? "font-mono text-transcript-body text-subtle"
            : "text-subtle"
      )}
      title={nativeTitle(preview)}
    >
      {preview}
    </span>
  );
}

/** Keep plain names on one line only while the user can expand them to read more. */
function ToolCallRowSummary({
  toolName,
  toolNameId,
  preview,
  previewVariant,
  expandable,
  isExpanded,
}: Pick<
  ToolCallRowLineProps,
  "toolName" | "toolNameId" | "preview" | "previewVariant" | "expandable" | "isExpanded"
>) {
  const plain = typeof toolName === "string";
  const expanded = expandable && isExpanded;
  const wrapName = !expandable || expanded || !plain;
  const wrapIdentifier = plain && wrapName;

  return (
    <span className={cn("flex min-w-0 items-center gap-x-1.5", wrapName && "flex-wrap gap-y-0.5")}>
      <span
        id={toolNameId}
        aria-hidden={expandable && plain ? true : undefined}
        data-slot="tool-call-row-tool"
        className={cn(
          "min-w-0 text-subtle transition-colors duration-base group-hover/tool-row:text-muted-foreground",
          wrapName ? "max-w-full wrap-anywhere whitespace-normal" : "truncate",
          wrapIdentifier && "text-balance"
        )}
        title={nativeTitle(toolName)}
      >
        {wrapIdentifier ? wrapToolIdentifier(toolName) : toolName}
      </span>
      {preview ? (
        <ToolCallRowPreview
          expanded={expanded}
          id={`${toolNameId}-preview`}
          preview={preview}
          variant={previewVariant}
        />
      ) : null}
    </span>
  );
}

/** Keep the trailing controls beside the summary, even in a wide transcript. */
export function ToolCallRowLine({
  toolName,
  toolNameId,
  preview,
  previewVariant,
  icon,
  stat,
  actions,
  status,
  expandable,
  isExpanded,
}: ToolCallRowLineProps) {
  const reduced = useReducedMotionConfig();
  return (
    <>
      {icon === null ? null : (
        <span
          data-slot="tool-call-row-icon-well"
          className="flex size-5 shrink-0 items-center justify-center rounded-xs"
        >
          {renderToolCallIcon(icon)}
        </span>
      )}
      <ToolCallRowSummary
        toolName={toolName}
        toolNameId={toolNameId}
        preview={preview}
        previewVariant={previewVariant}
        expandable={expandable}
        isExpanded={isExpanded}
      />
      {stat ? (
        <span
          data-slot="tool-call-row-stat"
          className="flex shrink-0 items-center gap-1 font-mono text-transcript-caption tabular-nums"
        >
          {stat}
        </span>
      ) : null}
      <span className="flex shrink-0 items-center gap-1 text-subtle">
        {/* The status glyph leads the trailing cluster. The copy control and
            chevron are opacity-0 at rest but stay in flow, so placing them
            first reserved their width before the × and pushed it away from the
            text (#2213). After the glyph they only occupy trailing space and
            fade in on hover/focus without moving the glyph. */}
        <ToolCallStatusIcon status={status} />
        {actions ? (
          <span
            data-slot="tool-call-row-actions"
            className={cn("relative z-10 flex shrink-0 items-center", REVEAL_CLASS)}
            onClick={event => event.stopPropagation()}
            onKeyDown={event => event.stopPropagation()}
            onPointerDown={event => event.stopPropagation()}
          >
            {actions}
          </span>
        ) : null}
        {expandable ? (
          <ChevronRight
            aria-hidden="true"
            data-slot="tool-call-row-chevron"
            className={cn(
              "size-3 shrink-0 text-subtle transition-[transform,opacity] duration-base ease-out motion-reduce:transition-none",
              isExpanded ? "rotate-90 text-muted-foreground opacity-100" : REVEAL_CLASS,
              reduced && "transition-none"
            )}
          />
        ) : null}
      </span>
    </>
  );
}

/** Chromium inserts spaces at wbr boundaries. Name the trigger from the original string
 * when available and use the rendered label for composed names. */
export function ToolCallRowHeader({
  isExpanded,
  status,
  plainName,
  statLabel,
  previewId,
  toolNameId,
  onToggle,
  children,
}: {
  isExpanded: boolean;
  status: ToolCallStatus;
  plainName?: string;
  statLabel?: string;
  previewId?: string;
  toolNameId: string;
  onToggle: () => void;
  children: React.ReactNode;
}) {
  const locale = useLocale();
  const statDescriptionId = React.useId();
  const triggerDescriptionId = React.useId();
  const statLabelledBy = statLabel ? ` ${statDescriptionId}` : "";
  const action = m.ui_controls_toggle_tool_call(
    {
      status:
        locale === "en"
          ? status
          : TOOL_CALL_LABEL[status]({}, { locale }).toLocaleLowerCase(locale),
    },
    { locale }
  );
  const label =
    plainName === undefined ? undefined : [plainName, statLabel, action].filter(Boolean).join(" ");
  return (
    <div
      data-slot="tool-call-row-header"
      className={cn(
        "relative flex w-fit max-w-full min-w-0 cursor-pointer items-center text-left",
        LINE_CLASS
      )}
    >
      <button
        type="button"
        data-slot="tool-call-row-trigger"
        aria-expanded={isExpanded}
        aria-describedby={previewId}
        aria-controls={isExpanded ? `${toolNameId}-details` : undefined}
        aria-label={label}
        aria-labelledby={
          label ? undefined : `${toolNameId}${statLabelledBy} ${triggerDescriptionId}`
        }
        className="absolute inset-0 rounded-md outline-none transition-colors duration-base ease-out hover:bg-chat-fill-user focus-visible:shadow-focus-inset"
        onClick={onToggle}
      />
      {label ? null : (
        <span id={triggerDescriptionId} className="sr-only">
          {action}
        </span>
      )}
      {!label && statLabel ? (
        <span id={statDescriptionId} className="sr-only">
          {statLabel}
        </span>
      ) : null}
      {children}
    </div>
  );
}

export function ToolCallRowStatic({ children }: { children: React.ReactNode }) {
  return (
    <div
      data-slot="tool-call-row-static"
      className={cn("flex w-fit max-w-full min-w-0 items-center", LINE_CLASS)}
    >
      {children}
    </div>
  );
}

export function ToolCallRowBody({
  id,
  errorMessage,
  status,
  variant,
  children,
}: {
  id: string;
  errorMessage?: React.ReactNode;
  status: ToolCallStatus;
  variant: "card" | "plain";
  children?: React.ReactNode;
}) {
  return (
    <div
      id={id}
      data-slot="tool-call-row-body"
      data-variant={variant}
      className={cn(
        "mt-1 mb-1.5 ml-7 flex min-w-0 cursor-default flex-col gap-2.5 text-small-body text-muted-foreground select-text",
        variant === "card"
          ? "max-h-80 overflow-auto rounded-lg border border-line-soft bg-chat-fill-code p-2.5"
          : null
      )}
      onClick={event => event.stopPropagation()}
      onPointerDown={event => event.stopPropagation()}
    >
      {errorMessage ? (
        <p
          data-slot="tool-call-row-error"
          className={cn(
            "font-mono text-transcript-caption leading-prose wrap-anywhere whitespace-pre-wrap",
            // Danger only for the failure that ended the turn (ADR-009); an
            // absorbed failure's detail reads in the settled ink.
            status === "failed" ? "text-destructive" : "text-muted-foreground"
          )}
        >
          {errorMessage}
        </p>
      ) : null}
      {children}
    </div>
  );
}
