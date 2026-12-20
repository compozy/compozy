import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type { ComputerId } from "@/lib/computer-scope";
import {
  useSessionMoveToComputerOffered,
  useSessionRewindOffered,
  useSessionSameSetupOffered,
} from "@/systems/session";

import type { CmdPaletteRankSignals } from "../lib/cmd-palette-types";
import {
  LINK_COMMAND,
  MOVE_TO_COMPUTER_COMMAND,
  MOVE_UNDER_COMMAND,
  REWIND_COMMAND,
  SAME_SETUP_COMMAND,
} from "../lib/palette-session-commands";
import { sessionIdOfWindowInstanceKey } from "../lib/session-window-identity";

export interface PaletteSessionFocus {
  worktreeScopeId: string;
  sessionId: string | null;
  remote?: boolean;
  computerId?: ComputerId;
}

export type PaletteFocusedCommandMatcher = (
  focusedSession: string | null,
  command: { label: string; keywords: string[] },
  query: string,
  destination: boolean,
  signals: CmdPaletteRankSignals | null
) => string | null;

function resolveFocusedCommandCandidates(
  {
    focus,
    query,
    destination,
    signals,
    matchFocusedCommand,
  }: {
    focus: PaletteSessionFocus | null;
    query: string;
    destination: boolean;
    signals: CmdPaletteRankSignals | null;
    matchFocusedCommand: PaletteFocusedCommandMatcher;
  },
  locale: Locale
) {
  const focusedCommand = (command: typeof LINK_COMMAND) =>
    matchFocusedCommand(
      focus?.sessionId ?? null,
      {
        label: command.label("en"),
        keywords: locale === "en" ? command.keywords : [...command.keywords, command.label(locale)],
      },
      query,
      destination,
      signals
    );
  return {
    linkSessionId: focusedCommand(LINK_COMMAND),
    moveSessionId: focus?.remote ? null : focusedCommand(MOVE_UNDER_COMMAND),
    // Only a focused window that can start it listens (a live, local user session).
    sameSetupCandidate: focus?.remote ? null : focusedCommand(SAME_SETUP_COMMAND),
    moveToComputerCandidate: sessionIdOfWindowInstanceKey(
      focusedCommand(MOVE_TO_COMPUTER_COMMAND),
      focus?.computerId
    ),
    rewindCandidate: sessionIdOfWindowInstanceKey(
      focusedCommand(REWIND_COMMAND),
      focus?.computerId
    ),
  };
}

/**
 * Resolves the focused-session command rows ("This session") offered by the OS command palette
 * when the search query matches their label or keywords.
 */
export function usePaletteFocusedSessionCommands(args: {
  focus: PaletteSessionFocus | null;
  query: string;
  destination: boolean;
  signals: CmdPaletteRankSignals | null;
  matchFocusedCommand: PaletteFocusedCommandMatcher;
}) {
  const locale = useLocale();
  const candidates = resolveFocusedCommandCandidates(args, locale);
  const sameSetupOffered = useSessionSameSetupOffered(candidates.sameSetupCandidate);
  const moveToComputerOffered = useSessionMoveToComputerOffered(candidates.moveToComputerCandidate);
  const rewindOffered = useSessionRewindOffered(candidates.rewindCandidate);

  return {
    linkSessionId: candidates.linkSessionId,
    moveSessionId: candidates.moveSessionId,
    sameSetupSessionId: sameSetupOffered ? candidates.sameSetupCandidate : null,
    moveToComputerSessionId: moveToComputerOffered ? candidates.moveToComputerCandidate : null,
    rewindSessionId: rewindOffered ? candidates.rewindCandidate : null,
  };
}
