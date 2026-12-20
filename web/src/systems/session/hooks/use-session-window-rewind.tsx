import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";
import { toast } from "@compozy/ui";

import type { SessionComposerSubmitInterceptor } from "@/components/assistant-ui/session-composer";

import { SessionCheckpointPickerDialog } from "../components/session-checkpoint-picker-dialog";
import { SessionRewindDialog } from "../components/session-rewind-dialog";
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
import { sessionWindowRewindStoreLogic } from "../stores/session-rewind-store";
import type { SessionPayload } from "../types";
import type {
  SessionCommandMenuCatalog,
  SessionCommandMenuItem,
  SessionCommandMenuSection,
} from "./use-session-commands";

/**
 * Ensures `/rewind` appears in the composer slash menu for rewind-eligible user sessions
 * and is hidden on ineligible sessions (`_uiux.md` S4, `US-006.EC-2`).
 */
export function withRewindCommandCatalog(
  catalog: SessionCommandMenuCatalog | undefined,
  eligible: boolean,
  locale: Locale = getLocale()
): SessionCommandMenuCatalog | undefined {
  const rewindCommand: SessionCommandMenuItem = {
    id: "builtin:rewind",
    token: "/rewind",
    label: m.session_actions_rewind({}, { locale }),
    description: m.session_actions_rewind_conversation_and_files_to_an_earlier_checkpoint(
      {},
      { locale }
    ),
    lane: "builtin",
    available: true,
  };
  if (!catalog || !Array.isArray(catalog.standaloneSections)) {
    if (!eligible) return catalog;
    return {
      standaloneSections: [
        {
          id: "builtin",
          label: m.session_actions_built_in({}, { locale }),
          commands: [rewindCommand],
        },
      ],
      inlineSkills: [],
    };
  }
  const sections: readonly SessionCommandMenuSection[] = catalog.standaloneSections;
  if (!eligible) {
    const standaloneSections: SessionCommandMenuSection[] = [];
    for (const section of sections) {
      const commands = section.commands.filter(
        (command: SessionCommandMenuItem) => command.token !== "/rewind"
      );
      if (commands.length > 0) {
        standaloneSections.push({ ...section, commands });
      }
    }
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
        ? { ...section, commands: [rewindCommand, ...section.commands] }
        : section
    );
    return { ...catalog, standaloneSections };
  }
  return {
    ...catalog,
    standaloneSections: [
      {
        id: "builtin",
        label: m.session_actions_built_in({}, { locale }),
        commands: [rewindCommand],
      },
      ...sections,
    ],
  };
}

/**
 * Coordinates S1–S4 rewind flows for one session window using XState Store:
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
  const locale = useLocale();

  const refusal = readOnly
    ? (sessionRewindRefusal(session, { hasLiveGoal }, locale) ??
      m.session_actions_this_session_is_read_only({}, { locale }))
    : sessionRewindRefusal(session, { hasLiveGoal }, locale);
  const eligible = !readOnly && canRewindSession(session, { hasLiveGoal }, locale);

  const store = useStore(sessionWindowRewindStoreLogic);
  const picker = useSelector(store, state => state.context.picker);
  const dialog = useSelector(store, state => state.context.dialog);
  const unresolvedAttempt = useSelector(store, state => state.context.unresolvedAttempt);

  const openPicker = (initialQuery = "") => {
    if (!eligible) {
      if (refusal) toast.error(refusal);
      return;
    }
    store.trigger.pickerOpened({ initialQuery });
  };

  const openForMessage = (target: SessionRewindTarget, fromPicker = false) => {
    if (!eligible) {
      if (refusal) toast.error(refusal);
      return;
    }
    store.trigger.dialogOpened({ target, fromPicker });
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
        toast.error(
          refusal ?? m.session_actions_managed_sessions_cannot_be_rewound({}, { locale })
        );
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
      {picker.open ? (
        <SessionCheckpointPickerDialog
          initialQuery={picker.query}
          key={picker.nonce}
          onOpenChange={open => {
            if (!open) store.trigger.pickerClosed();
          }}
          onQueryChange={query => store.trigger.pickerQueryChanged({ query })}
          onSelect={target => openForMessage(target, true)}
          open={picker.open}
          profileName={session.profile_name}
          sessionId={session.id}
          workspaceId={workspaceId}
        />
      ) : null}

      {dialog ? (
        <SessionRewindDialog
          key={dialog.nonce}
          onBack={
            dialog.fromPicker && unresolvedAttempt === null
              ? () => store.trigger.returnedToPicker()
              : undefined
          }
          onOpenChange={open => {
            if (!open) store.trigger.dialogClosed();
          }}
          onUnresolvedAttemptChange={attempt => store.trigger.unresolvedAttemptUpdated({ attempt })}
          open
          profileName={session.profile_name}
          sessionId={session.id}
          target={unresolvedAttempt?.target ?? dialog.target}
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
