import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Button, StateGlyph, toast } from "@compozy/ui";
import { ArrowUpRight, CircleStop } from "@compozy/ui/icons";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { remoteRejectionMessage } from "@/lib/remote-error-copy";
import { useProfileReadScopeParams } from "@/systems/profiles";
import {
  TerminalApiError,
  terminalCatalogQuery,
  terminalKeys,
  terminalScope,
  type TerminalInfo,
} from "@/systems/terminal/parts";

import { requestSessionTerminalInputFocus } from "../lib/session-terminal-input-focus";
import { stopTerminal, type SessionTerminalScope } from "../lib/session-terminal-stop";

/** The jump from a transcript row to its terminal, beside the session. */
export function OpenTerminalAction({
  terminalId,
  onOpen,
}: {
  terminalId: string;
  onOpen: () => void;
}) {
  const locale = useLocale();
  const label = m.transcript_cards_open_terminal({}, { locale });
  return (
    <Button
      aria-label={label}
      className="text-subtle hover:text-fg"
      data-testid={`session-terminal-open-${terminalId}`}
      onClick={onOpen}
      size="icon-xs"
      title={label}
      type="button"
      variant="ghost"
    >
      <ArrowUpRight aria-hidden="true" className="size-3" />
    </Button>
  );
}

/** Stop for a run that still goes, by the same rules as the session's terminal list. */
export function StopTerminalAction({
  scope,
  terminal,
  title,
}: {
  scope: SessionTerminalScope;
  terminal: TerminalInfo;
  title: string;
}) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  // An all-profiles view only reads.
  const readOnly = useProfileReadScopeParams().all_profiles;
  const stop = useMutation({
    networkMode: "always",
    mutationFn: () => stopTerminal(scope, terminal),
    onError: error =>
      toast.error(
        error instanceof TerminalApiError
          ? remoteRejectionMessage(error.code, error.message, error.details, locale)
          : m.transcript_cards_terminal_stop_failed({}, { locale })
      ),
    onSettled: () => {
      const { workspaceId, profile, computerId } = scope;
      const query = terminalScope(workspaceId, profile, false, computerId);
      return Promise.all([
        queryClient.invalidateQueries({
          queryKey: terminalCatalogQuery(query).queryKey,
          exact: true,
        }),
        queryClient.invalidateQueries({
          queryKey: terminalKeys.forComputer(query.computerId).inputRequests(query.key),
          exact: true,
        }),
      ]);
    },
  });
  if (readOnly) return null;
  const label = stop.isPending
    ? m.transcript_cards_terminal_stopping({ title }, { locale })
    : m.transcript_cards_terminal_stop({ title }, { locale });
  return (
    <Button
      // Not `disabled`: the keyboard keeps its place while the stop settles.
      aria-disabled={stop.isPending}
      aria-label={label}
      className="text-subtle hover:text-fg"
      data-testid={`session-terminal-stop-${terminal.id}`}
      onClick={() => {
        if (!stop.isPending) stop.mutate();
      }}
      size="icon-xs"
      title={label}
      type="button"
      variant="ghost"
    >
      {stop.isPending ? (
        <StateGlyph size="sm" state="running" />
      ) : (
        <CircleStop aria-hidden="true" className="size-3" />
      )}
    </Button>
  );
}

/** Whether the window that holds this element asks its terminal questions above the composer. */
function questionsAreBeside(element: HTMLElement): boolean {
  const root = element.closest('[data-slot="os-window-surface"]') ?? element.ownerDocument;
  return root.querySelector('[data-slot="session-terminal-input-list"]') !== null;
}

/** The terminal waits for the operator. The mark leads to the card, else to the terminal. */
export function TerminalInputMark({
  sessionId,
  requestId,
  onOpen,
}: {
  sessionId: string;
  requestId: string;
  onOpen: (() => void) | undefined;
}) {
  const locale = useLocale();
  return (
    <Button
      // Above the row's own trigger, which covers the whole line.
      className="relative z-10 h-5 px-1.5"
      data-testid={`session-terminal-input-mark-${requestId}`}
      onClick={event => {
        if (questionsAreBeside(event.currentTarget)) {
          requestSessionTerminalInputFocus(sessionId, requestId);
        } else onOpen?.();
      }}
      size="xs"
      type="button"
      variant="quiet"
    >
      <StateGlyph size="sm" state="attention" />
      {m.transcript_cards_terminal_needs_input({}, { locale })}
    </Button>
  );
}
