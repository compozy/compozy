"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useReducedMotionConfig } from "motion/react";
import * as React from "react";

import { ChevronRight, WrenchIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Pill, type PillProps } from "./pill";
import type { ToolCallIconComponent, ToolCallRowProps, ToolCallStatus } from "./tool-call-row";
import { toolCallStatusLabel, toolCallStatusWord } from "./tool-call-label";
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

// One text axis for every transcript line: 4px of padding, the 20px icon well
// and an 8px gap start the text at 32px. Each item is one 20px line box
// anchored to the top, so a wrapped name or target keeps the icon and the
// trailing cluster on the first line.
const LINE_CLASS = "min-h-6 items-start gap-2 rounded-md px-1 py-0.5 text-small-body leading-5";

/** Centers a trailing item on the first 20px line of the row. */
const FIRST_LINE_CLASS = "flex h-5 items-center";

/** Trailing affordances stay out of the resting read: they surface on hover, focus, or open. */
const REVEAL_CLASS =
  "opacity-0 transition-opacity duration-base ease-out group-hover/tool-row:opacity-100 group-focus-within/tool-row:opacity-100 group-data-[expanded=true]/tool-row:opacity-100 pointer-coarse:opacity-100 motion-reduce:transition-none";

interface ToolCallRowBadgeProps extends Omit<
  PillProps,
  "size" | "tone" | "solid" | "form" | "active" | "pulse" | "render"
> {
  /** `destructive` marks a failure such as an exit code. `warning` marks an expiry. */
  tone?: "neutral" | "destructive" | "warning";
  /** Leading glyph. Mark it `aria-hidden` when the text states the same thing. */
  icon?: React.ReactNode;
}

/**
 * The 18px status or meta badge of a tool row: an exit code, a server name or
 * an outcome. It keeps one height in every tone and truncates a long value.
 */
export function ToolCallRowBadge({
  tone = "neutral",
  icon,
  className,
  children,
  ...props
}: ToolCallRowBadgeProps) {
  return (
    <Pill
      size="xs"
      tone={tone}
      className={cn(
        "max-w-full min-w-0 shrink gap-1 rounded-xxs text-transcript-caption font-medium tabular-nums",
        className
      )}
      {...props}
    >
      {icon}
      <span className="min-w-0 truncate">{children}</span>
    </Pill>
  );
}

/** A declined or timed-out call states its outcome in words; the other states use the glyph alone. */
function ToolCallRowStatus({ status }: { status: ToolCallStatus }) {
  const locale = useLocale();
  if (status !== "declined" && status !== "timed_out") {
    return <ToolCallStatusIcon status={status} />;
  }
  return (
    <ToolCallRowBadge
      data-status={status}
      tone={status === "timed_out" ? "warning" : "neutral"}
      icon={<ToolCallStatusIcon status={status} decorative className="text-current" />}
    >
      {toolCallStatusLabel(status, locale)}
    </ToolCallRowBadge>
  );
}

interface ToolCallRowLineProps {
  toolName: React.ReactNode;
  toolNameId: string;
  preview?: React.ReactNode;
  previewVariant: NonNullable<ToolCallRowProps["previewVariant"]>;
  icon: ToolCallRowProps["icon"];
  stat?: React.ReactNode;
  badges?: React.ReactNode;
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
          ? "rounded-xs bg-hover px-1.5 py-px font-mono text-transcript-body leading-4.5 text-muted-foreground transition-colors duration-base group-hover/tool-row:text-fg"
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

const VERB_LIMIT = 24;

/** A verb such as "Opened" stays whole beside its object. A tool identifier can lose its end. */
function isVerb(name: string): boolean {
  return name.length <= VERB_LIMIT && !/[_.:/-]/.test(name);
}

/** The verb or the tool identifier at the start of the summary. */
function ToolCallRowName({
  id,
  name,
  wrap,
  hasObject,
  labelled,
}: {
  id: string;
  name: React.ReactNode;
  wrap: boolean;
  hasObject: boolean;
  /** The row trigger already carries the name, so assistive technology skips this copy. */
  labelled: boolean;
}) {
  const text = typeof name === "string" ? name : undefined;
  const whole = !wrap && hasObject && text !== undefined && isVerb(text);
  return (
    <span
      id={id}
      aria-hidden={labelled && text !== undefined ? true : undefined}
      data-slot="tool-call-row-tool"
      className={cn(
        "min-w-0 text-subtle transition-colors duration-base group-hover/tool-row:text-muted-foreground",
        wrap ? "max-w-full wrap-anywhere whitespace-normal" : "truncate",
        whole && "shrink-0",
        wrap && text !== undefined && "text-balance"
      )}
      title={text}
    >
      {wrap && text !== undefined ? wrapToolIdentifier(text) : name}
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
  const expanded = expandable && isExpanded;
  const wrapName = !expandable || expanded || typeof toolName !== "string";

  return (
    <span className={cn("flex min-w-0 items-start gap-x-1.5", wrapName && "flex-wrap gap-y-0.5")}>
      <ToolCallRowName
        id={toolNameId}
        name={toolName}
        wrap={wrapName}
        hasObject={Boolean(preview)}
        labelled={expandable}
      />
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
  badges,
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
          className={cn(
            FIRST_LINE_CLASS,
            "shrink-0 gap-1 font-mono text-transcript-caption tabular-nums"
          )}
        >
          {stat}
        </span>
      ) : null}
      {badges ? (
        <span
          id={`${toolNameId}-badges`}
          data-slot="tool-call-row-badges"
          className={cn(FIRST_LINE_CLASS, "max-w-full min-w-0 gap-1.5")}
        >
          {badges}
        </span>
      ) : null}
      <span className={cn(FIRST_LINE_CLASS, "shrink-0 gap-1 text-subtle")}>
        {/* The status leads the trailing cluster and the chevron follows it.
            The copy control is opacity-0 at rest but stays in flow, so placing
            it first reserved its width before the × and pushed it away from
            the text (#2213). At the end it only occupies trailing space and
            fades in on hover/focus without moving the status or the chevron. */}
        <ToolCallRowStatus status={status} />
        {expandable ? (
          <ChevronRight
            aria-hidden="true"
            data-slot="tool-call-row-chevron"
            className={cn(
              "size-3 shrink-0 text-subtle transition-transform duration-base ease-out motion-reduce:transition-none",
              isExpanded && "rotate-90",
              reduced && "transition-none"
            )}
          />
        ) : null}
        {actions ? (
          <span
            data-slot="tool-call-row-actions"
            className={cn("relative z-10 flex shrink-0 items-center gap-0.5", REVEAL_CLASS)}
            onClick={event => event.stopPropagation()}
            onKeyDown={event => event.stopPropagation()}
            onPointerDown={event => event.stopPropagation()}
          >
            {actions}
          </span>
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
  describedBy,
  toolNameId,
  onToggle,
  children,
}: {
  isExpanded: boolean;
  status: ToolCallStatus;
  plainName?: string;
  statLabel?: string;
  /** Ids of the preview and the badges; they describe the trigger. */
  describedBy?: string;
  toolNameId: string;
  onToggle: () => void;
  children: React.ReactNode;
}) {
  const locale = useLocale();
  const statDescriptionId = React.useId();
  const triggerDescriptionId = React.useId();
  const statLabelledBy = statLabel ? ` ${statDescriptionId}` : "";
  const action = m.ui_controls_toggle_tool_call(
    { status: toolCallStatusWord(status, locale) },
    { locale }
  );
  const label =
    plainName === undefined ? undefined : [plainName, statLabel, action].filter(Boolean).join(" ");
  return (
    <div
      data-slot="tool-call-row-header"
      className={cn("relative flex w-fit max-w-full min-w-0 cursor-pointer text-left", LINE_CLASS)}
    >
      <button
        type="button"
        data-slot="tool-call-row-trigger"
        aria-expanded={isExpanded}
        aria-describedby={describedBy}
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
      className={cn("flex w-fit max-w-full min-w-0", LINE_CLASS)}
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
        "mt-1 mb-1.5 ml-8 flex min-w-0 cursor-default flex-col gap-2.5 text-small-body text-muted-foreground select-text",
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
