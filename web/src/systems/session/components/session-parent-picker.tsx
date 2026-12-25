import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";
import { CornerDownRight, CornerLeftUp } from "@compozy/ui/icons";
import {
  Button,
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@compozy/ui";

import { useSessionTitleOf } from "../hooks/use-session-display-title";
import { sessionCanMakeTopLevel, sessionMoveUnderRefusal } from "../lib/session-reparent";
import type { SessionPayload } from "../types";

export interface SessionParentPickerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The session choosing a parent; `null` while its read is in flight or failed. */
  source: SessionPayload | null;
  sourceFailed: boolean;
  /** Eligible parents for the current search, already scoped by the owning host. */
  candidates: readonly SessionPayload[];
  search: string;
  onSearchChange: (search: string) => void;
  loading: boolean;
  /** The rows belong to a previous search while the next one loads. */
  stale: boolean;
  /** Appending another page beneath already-visible candidates. */
  loadingMore?: boolean;
  failed: boolean;
  onRetry: () => void;
  hasMore: boolean;
  onLoadMore: () => void;
  /** A move is in flight; every choice waits for it. */
  pending: boolean;
  onChoose: (parent: SessionPayload) => void;
  onMakeTopLevel: () => void;
}

/**
 * Move under…: pick the session this one nests under, or return a nested child
 * to the top level. Keyboard-first: typing searches the project's sessions and
 * Enter moves under the selected one. An ineligible session states why instead
 * of listing parents the daemon would refuse, with Make top-level focused when
 * the session can go back to the top level.
 */
export function SessionParentPicker(props: SessionParentPickerProps) {
  const locale = useLocale();

  const { open, onOpenChange, source } = props;
  const titleOf = useSessionTitleOf(ownerScope(source));
  const title = source ? titleOf(source) : "";
  const choosing = source !== null && sessionMoveUnderRefusal(source, locale) === null;
  return (
    <CommandDialog
      className="sm:max-w-lg"
      description={
        title
          ? m.session_dialogs_choose_parent_for_session({ title }, { locale })
          : m.session_dialogs_choose_a_parent_session({}, { locale })
      }
      onOpenChange={onOpenChange}
      open={open}
      title={m.session_dialogs_move_under_another_session({}, { locale })}
    >
      {choosing ? (
        <SessionParentSearch {...props} title={title} />
      ) : (
        <SessionParentUnavailable {...props} />
      )}
    </CommandDialog>
  );
}

function SessionParentUnavailable({
  source,
  sourceFailed,
  pending,
  onMakeTopLevel,
}: SessionParentPickerProps) {
  const locale = useLocale();

  const refusal = source ? sessionMoveUnderRefusal(source, locale) : null;
  const canMakeTopLevel = source !== null && sessionCanMakeTopLevel(source);
  return (
    <div className="flex flex-col items-start gap-3 p-3" data-testid="session-parent-picker">
      {source === null ? (
        <p className="text-small-body text-muted-foreground" role="status">
          {sourceFailed
            ? m.session_dialogs_couldnt_load_this_session({}, { locale })
            : m.session_dialogs_loading_session({}, { locale })}
        </p>
      ) : (
        <p
          className="text-small-body text-muted-foreground"
          data-testid="session-parent-picker-refusal"
          role="note"
        >
          {refusal}
        </p>
      )}
      {canMakeTopLevel ? (
        <Button
          autoFocus
          data-testid="session-parent-picker-top-level"
          disabled={pending}
          onClick={onMakeTopLevel}
          size="sm"
          type="button"
          variant="outline"
        >
          <CornerLeftUp aria-hidden="true" />
          {m.session_dialogs_make_top_level({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

/** Enter on a page button pages; it must not reach the list and choose the highlighted row. */
function stopCommandEnter(event: KeyboardEvent<HTMLButtonElement>) {
  if (event.key === "Enter") event.stopPropagation();
}

/** The source's owner: its candidates share it, so their agent labels come from its catalog. */
function ownerScope(source: SessionPayload | null) {
  return {
    workspace: source?.workspace_id,
    profile: source?.profile_name,
    enabled: source !== null,
  };
}

function SessionParentSearch({
  source,
  title,
  candidates,
  search,
  onSearchChange,
  loading,
  stale,
  loadingMore = false,
  failed,
  onRetry,
  hasMore,
  onLoadMore,
  pending,
  onChoose,
}: SessionParentPickerProps & { title: string }) {
  const locale = useLocale();

  const titleOf = useSessionTitleOf(ownerScope(source));
  const locked = pending || stale;
  return (
    <Command
      className="h-auto"
      data-testid="session-parent-picker"
      label={m.session_dialogs_search_sessions({}, { locale })}
      shouldFilter={false}
    >
      <CommandInput
        autoFocus
        onValueChange={onSearchChange}
        placeholder={m.session_dialogs_move_title_under({ title }, { locale })}
        value={search}
        variant="quiet"
      />
      <CommandList className="max-h-[min(24rem,50vh)]" aria-busy={stale || undefined}>
        {failed ? (
          <div className="flex items-center gap-2 px-3 py-2 text-small-body" role="alert">
            {m.session_dialogs_couldnt_load_sessions({}, { locale })}
            <Button type="button" size="sm" variant="ghost" onClick={onRetry}>
              {m.session_dialogs_try_again({}, { locale })}
            </Button>
          </div>
        ) : loading ? (
          <p className="px-3 py-2 text-small-body text-muted-foreground" role="status">
            {m.session_dialogs_loading_sessions({}, { locale })}
          </p>
        ) : (
          <>
            <CommandEmpty>{m.session_dialogs_no_sessions_match({}, { locale })}</CommandEmpty>
            {candidates.length > 0 ? (
              <CommandGroup heading={m.session_dialogs_sessions_2({}, { locale })}>
                {candidates.map(parent => (
                  <CommandItem
                    data-testid={`session-parent-picker-${parent.id}`}
                    disabled={locked}
                    key={parent.id}
                    onSelect={() => {
                      if (!locked) onChoose(parent);
                    }}
                    value={parent.id}
                  >
                    <CornerDownRight aria-hidden="true" className="text-subtle" />
                    <span className="min-w-0 flex-1 truncate">{titleOf(parent)}</span>
                    <span className="ms-auto shrink-0 ps-3 text-micro text-subtle">
                      {parent.agent_name}
                    </span>
                  </CommandItem>
                ))}
              </CommandGroup>
            ) : null}
          </>
        )}
      </CommandList>
      {hasMore ? (
        <div className="flex justify-end border-t border-line p-2">
          <span className="sr-only" role="status">
            {loadingMore ? m.session_dialogs_loading_more_sessions({}, { locale }) : ""}
          </span>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
            aria-disabled={stale || loadingMore || undefined}
            onClick={() => {
              if (stale || loadingMore) return;
              onLoadMore();
            }}
            onKeyDown={stopCommandEnter}
          >
            {stale || loadingMore
              ? m.session_dialogs_loading({}, { locale })
              : m.session_dialogs_load_more({}, { locale })}
          </Button>
        </div>
      ) : null}
    </Command>
  );
}
