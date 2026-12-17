import { useEffect, useEffectEvent, useState } from "react";
import { toast } from "@compozy/ui";

import type { SessionComposerSubmitInterceptor } from "@/components/assistant-ui/session-composer";

import { SessionCheckpointPickerDialog } from "../components/session-checkpoint-picker-dialog";
import {
  SessionRewindDialog,
  type UnresolvedRewindAttempt,
} from "../components/session-rewind-dialog";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import {
  canRewindSession,
  parseRewindCommand,
  sessionRewindRefusal,
} from "../lib/session-rewind-copy";
import {
  subscribeSessionRewindPicker,
  subscribeWindowSessionRewindPicker,
} from "../lib/session-rewind-request";
import type { SessionPayload } from "../types";
import type {
  SessionCommandMenuCatalog,
  SessionCommandMenuItem,
  SessionCommandMenuSection,
} from "./use-session-commands";

const REWIND_SLASH_COMMAND: SessionCommandMenuItem = {
  id: "builtin:rewind",
  token: "/rewind",
  label: "Rewind",
  description: "Rewind conversation and files to an earlier checkpoint",
  lane: "builtin",
  available: true,
};

/**
 * Ensures `/rewind` appears in the composer slash menu for rewind-eligible user sessions
 * and is hidden on ineligible sessions (`_uiux.md` S4, `US-006.EC-2`).
 */
export function withRewindCommandCatalog(
  catalog: SessionCommandMenuCatalog | undefined,
  eligible: boolean
): SessionCommandMenuCatalog | undefined {
  if (!catalog || !Array.isArray(catalog.standaloneSections)) {
    if (!eligible) return catalog;
    return {
      standaloneSections: [{ id: "builtin", label: "Built-in", commands: [REWIND_SLASH_COMMAND] }],
      inlineSkills: [],
    };
  }
  const sections: readonly SessionCommandMenuSection[] = catalog.standaloneSections;
  if (!eligible) {
    const standaloneSections = sections
      .map((section: SessionCommandMenuSection) => ({
        ...section,
        commands: section.commands.filter(
          (command: SessionCommandMenuItem) => command.token !== "/rewind"
        ),
      }))
      .filter((section: SessionCommandMenuSection) => section.commands.length > 0);
    return { ...catalog, standaloneSections };
  }
  const alreadyPresent = sections.some((section: SessionCommandMenuSection) =>
    section.commands.some((command: SessionCommandMenuItem) => command.token === "/rewind")
  );
  if (alreadyPresent) return catalog;
  const builtinIndex = sections.findIndex(
    (section: SessionCommandMenuSection) => section.id === "builtin"
  );
  if (builtinIndex >= 0) {
    const standaloneSections = sections.map((section: SessionCommandMenuSection, index: number) =>
      index === builtinIndex
        ? { ...section, commands: [REWIND_SLASH_COMMAND, ...section.commands] }
        : section
    );
    return { ...catalog, standaloneSections };
  }
  return {
    ...catalog,
    standaloneSections: [
      { id: "builtin", label: "Built-in", commands: [REWIND_SLASH_COMMAND] },
      ...sections,
    ],
  };
}

interface RewindDialogState {
  target: SessionRewindTarget;
  fromPicker: boolean;
  nonce: number;
}

/**
 * Coordinates S1–S4 rewind flows for one session window:
 * - Message action "Rewind to here" → `SessionRewindDialog`
 * - Composer `/rewind` slash command & command palette `session.rewind` →
 *   `SessionCheckpointPickerDialog` → `SessionRewindDialog` (with Back to Checkpoints).
 */
export function useSessionWindowRewind({
  windowId,
  session,
  workspaceId,
  focused = false,
  hasLiveGoal = false,
  readOnly = false,
}: {
  windowId: string;
  session: SessionPayload;
  workspaceId: string;
  focused?: boolean;
  hasLiveGoal?: boolean;
  readOnly?: boolean;
}) {
  const refusal = readOnly
    ? (sessionRewindRefusal(session, { hasLiveGoal }) ?? "This session is read-only.")
    : sessionRewindRefusal(session, { hasLiveGoal });
  const eligible = !readOnly && canRewindSession(session, { hasLiveGoal });

  const [pickerState, setPickerState] = useState<{
    open: boolean;
    initialQuery: string;
    nonce: number;
  }>({ open: false, initialQuery: "", nonce: 0 });
  const [dialogState, setDialogState] = useState<RewindDialogState | null>(null);
  const [unresolvedAttempt, setUnresolvedAttempt] = useState<UnresolvedRewindAttempt | null>(null);

  const openPicker = (initialQuery = "") => {
    if (!eligible) {
      if (refusal) toast.error(refusal);
      return;
    }
    // Keep any unresolved rewind attempt locked across close/reopen (`CR-005`).
    if (unresolvedAttempt !== null) {
      setPickerState(current => ({ ...current, open: false }));
      setDialogState(current => ({
        target: unresolvedAttempt.target,
        fromPicker: false,
        nonce: (current?.nonce ?? 0) + 1,
      }));
      return;
    }
    setDialogState(null);
    setPickerState(current => ({
      open: true,
      initialQuery,
      nonce: current.nonce + 1,
    }));
  };

  const openForMessage = (target: SessionRewindTarget, fromPicker = false) => {
    if (!eligible) {
      if (refusal) toast.error(refusal);
      return;
    }
    if (unresolvedAttempt !== null) {
      setPickerState(current => ({ ...current, open: false }));
      setDialogState(current => ({
        target: unresolvedAttempt.target,
        fromPicker: false,
        nonce: (current?.nonce ?? 0) + 1,
      }));
      return;
    }
    setPickerState(current => ({ ...current, open: false }));
    setDialogState(current => ({
      target,
      fromPicker,
      nonce: (current?.nonce ?? 0) + 1,
    }));
  };

  const onPaletteOpen = useEffectEvent(() => openPicker(""));

  useEffect(() => {
    if (!focused || !eligible) return;
    const stopSession = subscribeSessionRewindPicker(session.id, () => onPaletteOpen());
    const stopWindow = subscribeWindowSessionRewindPicker(windowId, () => onPaletteOpen());
    return () => {
      stopSession();
      stopWindow();
    };
  }, [eligible, focused, session.id, windowId]);

  const submitInterceptor: SessionComposerSubmitInterceptor = {
    claims: text => parseRewindCommand(text) !== null,
    submit: ({ text }) => {
      const command = parseRewindCommand(text);
      if (!command) return false;
      if (!eligible) {
        toast.error(refusal ?? "Managed sessions cannot be rewound.");
        return false;
      }
      openPicker(command.query);
      // Clearing only the text preserves any attached files in the composer (`US-006.EC-4`).
      return true;
    },
  };

  const onCommandAction = (token: string): boolean => {
    if (token !== "/rewind" || !eligible) return false;
    openPicker("");
    return true;
  };

  const dialogs = (
    <>
      {pickerState.open ? (
        <SessionCheckpointPickerDialog
          initialQuery={pickerState.initialQuery}
          key={pickerState.nonce}
          onOpenChange={open => {
            if (!open) setPickerState(current => ({ ...current, open: false }));
          }}
          onSelect={target => openForMessage(target, true)}
          open={pickerState.open}
          profileName={session.profile_name}
          sessionId={session.id}
          workspaceId={workspaceId}
        />
      ) : null}

      {dialogState ? (
        <SessionRewindDialog
          key={dialogState.nonce}
          onBack={
            dialogState.fromPicker && unresolvedAttempt === null
              ? () => {
                  setDialogState(null);
                  setPickerState(current => ({ ...current, open: true }));
                }
              : undefined
          }
          onOpenChange={open => {
            if (!open) setDialogState(null);
          }}
          onUnresolvedAttemptChange={setUnresolvedAttempt}
          open
          profileName={session.profile_name}
          sessionId={session.id}
          target={unresolvedAttempt?.target ?? dialogState.target}
          unresolvedAttempt={unresolvedAttempt}
          workspaceId={workspaceId}
        />
      ) : null}
    </>
  );

  return {
    eligible,
    openPicker,
    requestRewind: eligible ? (target: SessionRewindTarget) => openForMessage(target, false) : null,
    submitInterceptor,
    onCommandAction,
    dialogs,
  };
}
