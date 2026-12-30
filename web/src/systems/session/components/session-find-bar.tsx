import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown, ChevronUp, X } from "@compozy/ui/icons";
import { useEffect, useRef, type ComponentProps, type KeyboardEvent } from "react";

import {
  Button,
  hasKeyModifier,
  isImeKey,
  Kbd,
  KbdGroup,
  SearchInput,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { findStepOf } from "@/lib/find-step";
import { cn } from "@/lib/utils";

import { formatMessageTimestamp } from "../lib/format-timestamp";
import {
  findCountLabel,
  findMatchIndex,
  findMatchSpeaker,
  findSnippetSegments,
  type SessionFindSnippetSegment,
} from "../lib/session-navigation";
import type { SessionTranscriptSearchMatch } from "../types";
import type { SessionFindModel } from "../hooks/use-session-navigation";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

/** An icon control that names itself and its shortcut in a tooltip. */
function FindIconButton({
  label,
  shortcut,
  children,
  ...props
}: Omit<ComponentProps<typeof Button>, "aria-label"> & { label: string; shortcut: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button type="button" variant="ghost" size="icon-xs" aria-label={label} {...props} />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent className="gap-1.5">
        {label}
        <Kbd>{shortcut}</Kbd>
      </TooltipContent>
    </Tooltip>
  );
}

export interface SessionFindBarProps {
  /** The host's `useSessionFind` model: the host owns it so marks and folds read the same matches. */
  find: SessionFindModel;
  agentName: string;
  /** Changes when ⌘F fires while the bar is already open: the field takes focus again. */
  focusKey?: number;
  /** Whether the entry starting at `sequence` sits behind a settled fold right now. */
  isSequenceFolded?: (sequence: number) => boolean;
  /** Esc / close: the host unmounts the bar and returns focus to the composer. */
  onClose: () => void;
  /** The entry's timestamp when the host can resolve one from the loaded transcript. */
  resolveMatchTime?: (match: SessionTranscriptSearchMatch) => number | null;
  /** The match's marked text when its words can be apart; the literal query marks it otherwise. */
  resolveMatchSegments?: (match: SessionTranscriptSearchMatch) => SessionFindSnippetSegment[];
  /** The other session that sent the message; the role names the speaker otherwise. */
  resolveMatchSender?: (match: SessionTranscriptSearchMatch) => string | null;
  className?: string;
}

/** The host's own words for a jump that could not land (the store keeps the error as thrown). */
function jumpErrorText(error: unknown, locale: Locale): string {
  return error instanceof Error && error.message.length > 0
    ? error.message
    : m.transcript_couldnt_jump_to_that_match({}, { locale });
}

function FindKeys() {
  const locale = useLocale();

  return (
    <span
      className="inline-flex items-center gap-1.5 text-micro text-faint"
      data-testid="find-keys"
    >
      <KbdGroup>
        <Kbd>⏎</Kbd>
        <Kbd>⇧⏎</Kbd>
      </KbdGroup>
      {m.transcript_step({}, { locale })}
      <span aria-hidden="true">·</span>
      <Kbd>Esc</Kbd>
      {m.transcript_close_2({}, { locale })}
    </span>
  );
}

/**
 * Find in conversation (S8): a 40px bar docked under the window head — never
 * an overlay. The field queries the daemon's full-history search; the count
 * says how many in the whole session; the list gives who/snippet/time and
 * marks hits behind a fold. Enter or ⌘G steps, Shift goes back, Esc closes;
 * ↑/↓ move the selection without jumping. Jumping loads older history and
 * opens folds through the host's handlers; the reader owns the position.
 */
export function SessionFindBar({
  find,
  agentName,
  focusKey = 0,
  isSequenceFolded,
  onClose,
  resolveMatchTime,
  resolveMatchSegments,
  resolveMatchSender,
  className,
}: SessionFindBarProps) {
  const locale = useLocale();

  const inputRef = useRef<HTMLInputElement | null>(null);
  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [focusKey]);

  const activeIndex = findMatchIndex(find.matches, find.activeSequence);
  const hasQuery = find.committedQuery.length > 0 || find.draftQuery.trim().length > 0;
  const hasMatches = find.matches.length > 0;
  const loadingOlder = find.jump?.phase === "loading";
  const activeId =
    find.activeSequence === null ? undefined : `session-find-match-${find.activeSequence}`;

  const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (isImeKey(event)) return;
    if (event.key === "Escape") {
      event.preventDefault();
      onClose();
      return;
    }
    const step = event.key === "Enter" ? (event.shiftKey ? -1 : 1) : findStepOf(event);
    if (step !== null) {
      event.preventDefault();
      if (hasMatches) find.step(step);
      return;
    }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      if (!hasMatches || hasKeyModifier(event)) return;
      event.preventDefault();
      const delta = event.key === "ArrowDown" ? 1 : -1;
      const next = (activeIndex + delta + find.matches.length) % find.matches.length;
      find.select(find.matches[next]!.sequence);
    }
  };

  // The search landmark is a `<form role="search">`: native semantics in every
  // browser and in the jsdom test environment (which still maps `<search>` to
  // HTMLUnknownElement). The form never submits — Enter steps the matches.
  return (
    <form
      role="search"
      aria-label={m.transcript_find_in_conversation({}, { locale })}
      data-testid="session-find-bar"
      data-state={findBarState(find, hasQuery)}
      onKeyDown={handleKeyDown}
      onSubmit={event => event.preventDefault()}
      className={cn("relative flex flex-col border-b border-line bg-canvas", className)}
    >
      <div className="flex h-10 items-center gap-2 px-3">
        <SearchInput
          ref={inputRef}
          aria-activedescendant={activeId}
          aria-controls={hasMatches ? "session-find-matches" : undefined}
          aria-label={m.transcript_find_in_conversation({}, { locale })}
          containerClassName="min-w-0 flex-1 max-w-md"
          data-testid="session-find-input"
          onChange={find.setDraftQuery}
          placeholder={m.transcript_find_in_conversation({}, { locale })}
          value={find.draftQuery}
        />
        <span
          aria-live="polite"
          className="inline-flex shrink-0 items-center gap-1.5 font-mono text-micro text-muted-foreground tabular-nums"
          data-testid="session-find-count"
        >
          <FindStatus find={find} hasQuery={hasQuery} activeIndex={activeIndex} />
        </span>
        {hasMatches ? (
          <div className="flex shrink-0 items-center gap-0.5">
            <FindIconButton
              label={m.transcript_previous_match({}, { locale })}
              shortcut="⇧⏎"
              data-testid="session-find-previous"
              disabled={loadingOlder}
              onClick={() => find.step(-1)}
            >
              <ChevronUp aria-hidden="true" className="size-3" />
            </FindIconButton>
            <FindIconButton
              label={m.transcript_next_match({}, { locale })}
              shortcut="⏎"
              data-testid="session-find-next"
              disabled={loadingOlder}
              onClick={() => find.step(1)}
            >
              <ChevronDown aria-hidden="true" className="size-3" />
            </FindIconButton>
          </div>
        ) : null}
        {find.isError ? (
          <Button
            type="button"
            variant="ghost"
            size="xs"
            data-testid="session-find-retry"
            onClick={() => {
              find.retry();
              inputRef.current?.focus();
            }}
          >
            {m.transcript_try_again({}, { locale })}
          </Button>
        ) : null}
        <FindIconButton
          label={m.transcript_close_find({}, { locale })}
          shortcut="Esc"
          className="text-faint hover:text-fg"
          data-testid="session-find-close"
          onClick={onClose}
        >
          <X aria-hidden="true" className="size-3" />
        </FindIconButton>
      </div>
      <FindResults
        find={find}
        agentName={agentName}
        isSequenceFolded={isSequenceFolded}
        resolveMatchTime={resolveMatchTime}
        resolveMatchSegments={resolveMatchSegments}
        resolveMatchSender={resolveMatchSender}
        hasQuery={hasQuery}
      />
    </form>
  );
}

function findBarState(find: SessionFindModel, hasQuery: boolean): string {
  if (find.isError) return "error";
  if (find.jump?.phase === "loading") return "loading-older";
  if (find.isPending) return "searching";
  if (!hasQuery) return "empty";
  return find.matches.length > 0 ? "matches" : "no-matches";
}

function FindStatus({
  find,
  hasQuery,
  activeIndex,
}: {
  find: SessionFindModel;
  hasQuery: boolean;
  activeIndex: number;
}) {
  const locale = useLocale();

  if (!hasQuery) return <FindKeys />;
  if (find.isError)
    return <span className="text-destructive">{m.transcript_couldnt_search({}, { locale })}</span>;
  if (find.jumpError !== null)
    return (
      <span className="text-destructive" data-testid="session-find-jump-error">
        {jumpErrorText(find.jumpError, locale)}
      </span>
    );
  if (find.jump?.phase === "loading")
    return (
      <>
        <Spinner className="size-3" />
        {m.transcript_loading_older({}, { locale })}
        <span aria-hidden="true">·</span>
        {findCountLabel(activeIndex, find.matches.length, find.truncated, locale)}
      </>
    );
  if (find.isPending)
    return (
      <>
        <Spinner className="size-3" />
        {m.transcript_searching({}, { locale })}
      </>
    );
  return (
    <>
      {findCountLabel(activeIndex, find.matches.length, find.truncated, locale)}
      {find.appended > 0 ? (
        <>
          <span aria-hidden="true">·</span>
          <span className="text-faint" data-testid="session-find-appended">
            +{find.appended} {m.transcript_new({}, { locale })}
          </span>
        </>
      ) : null}
    </>
  );
}

function FindResults({
  find,
  agentName,
  isSequenceFolded,
  resolveMatchTime,
  resolveMatchSegments,
  resolveMatchSender,
  hasQuery,
}: Pick<
  SessionFindBarProps,
  | "find"
  | "agentName"
  | "isSequenceFolded"
  | "resolveMatchTime"
  | "resolveMatchSegments"
  | "resolveMatchSender"
> & {
  hasQuery: boolean;
}) {
  const locale = useLocale();

  if (!hasQuery || find.isError || (find.matches.length === 0 && find.isPending)) return null;
  return (
    <div
      data-testid="session-find-list"
      className="flex max-h-56 flex-col overflow-y-auto border-t border-line-soft py-1"
    >
      {find.matches.length > 0 ? (
        <div
          id="session-find-matches"
          role="listbox"
          aria-label={m.transcript_matches({}, { locale })}
          className="flex flex-col"
        >
          {find.matches.map(match => (
            <SessionFindMatchRow
              key={match.sequence}
              match={match}
              active={match.sequence === find.activeSequence}
              agentName={agentName}
              folded={isSequenceFolded?.(match.sequence) ?? false}
              segments={
                resolveMatchSegments?.(match) ??
                findSnippetSegments(match.snippet, find.committedQuery)
              }
              sender={resolveMatchSender?.(match) ?? null}
              timeMs={resolveMatchTime?.(match) ?? null}
              onJump={() => find.jumpTo(match.sequence)}
            />
          ))}
        </div>
      ) : (
        <p
          className="px-3 py-2 text-eyebrow text-muted-foreground"
          data-testid="session-find-empty"
          role="status"
        >
          {m.transcript_no_matches_for({}, { locale })}
          {find.committedQuery}
          {m.transcript_in_this_conversation({}, { locale })}
        </p>
      )}
      {find.truncated ? (
        <p
          className="px-3 py-1.5 font-mono text-micro text-faint"
          data-testid="session-find-truncated"
        >
          {m.transcript_showing_the_first({}, { locale })} {find.matches.length}{" "}
          {m.transcript_matches_refine_the_search_to_see_the_rest({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}

function SessionFindMatchRow({
  match,
  active,
  agentName,
  folded,
  segments,
  sender,
  timeMs,
  onJump,
}: {
  match: SessionTranscriptSearchMatch;
  active: boolean;
  agentName: string;
  folded: boolean;
  segments: SessionFindSnippetSegment[];
  sender: string | null;
  timeMs: number | null;
  onJump: () => void;
}) {
  const locale = useLocale();

  const { label } = useAgentIdentityView(agentName);
  const time = timeMs === null ? "" : formatMessageTimestamp(timeMs, locale);
  return (
    <button
      type="button"
      role="option"
      id={`session-find-match-${match.sequence}`}
      aria-selected={active}
      data-testid="session-find-match"
      data-sequence={match.sequence}
      data-folded={folded ? "true" : undefined}
      onClick={onJump}
      className={cn(
        "flex min-w-0 items-baseline gap-2 px-3 py-1.5 text-left text-transcript-body",
        "transition-colors duration-fast ease-out hover:bg-surface-2",
        active ? "bg-selected text-fg" : "text-muted-foreground"
      )}
    >
      <span className="min-w-14 max-w-36 shrink-0 truncate text-eyebrow text-subtle">
        {sender ?? findMatchSpeaker(match.role, agentName ? label : "", locale)}
      </span>
      <span className="min-w-0 flex-1 truncate">
        {segments.map((segment, index) =>
          segment.match ? (
            <mark
              key={index}
              data-testid="session-find-mark"
              className={cn(
                "rounded-xxs px-px text-inherit",
                active ? "bg-brand-tint-strong ring-1 ring-brand-dim" : "bg-surface-2"
              )}
            >
              {segment.text}
            </mark>
          ) : (
            <span key={index}>{segment.text}</span>
          )
        )}
        {folded ? (
          <span
            className="ml-1.5 rounded-xxs bg-surface-2 px-1 font-mono text-mono-id text-faint"
            data-testid="session-find-folded"
          >
            {m.transcript_folded({}, { locale })}
          </span>
        ) : null}
      </span>
      {time ? (
        <span className="shrink-0 font-mono text-micro text-faint tabular-nums">{time}</span>
      ) : null}
    </button>
  );
}
