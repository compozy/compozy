import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { useEffect } from "react";
import { useSelector, useStore } from "@xstate/store-react";

import {
  chordFromKeyboardEvent,
  shortcutLabel,
  WindowManagerSettingsError,
  type WindowManagerSettingsSection,
} from "@/systems/os";

import { withExpectedRevisionOption } from "../lib/revision";
import {
  globalShortcutRecorderLogic,
  type GlobalShortcutConflict,
} from "../stores/global-shortcut-recorder-store";
import type { WindowManagerBindingMutations } from "./use-window-manager-binding-mutations";

export interface GlobalShortcutRecorderModel {
  recording: string | null;
  announcement: string;
  error: string | null;
  conflict: GlobalShortcutConflict | null;
  saving: boolean;
  start: (commandId: string) => void;
  overwrite: () => void;
  dismissConflict: () => void;
}

export function useGlobalShortcutRecorder(
  section: WindowManagerSettingsSection,
  mutations: WindowManagerBindingMutations
): GlobalShortcutRecorderModel {
  const locale = useLocale();

  const store = useStore(globalShortcutRecorderLogic);
  const recording = useSelector(store, snapshot => snapshot.context.recording);
  const announcement = useSelector(store, snapshot => snapshot.context.announcement);
  const error = useSelector(store, snapshot => snapshot.context.error);
  const conflict = useSelector(store, snapshot => snapshot.context.conflict);
  const { commit } = mutations;

  useEffect(() => {
    if (recording === null) return undefined;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        store.trigger.cancelled({
          announcement: m.settings_layout_recording_cancelled({}, { locale: getLocale() }),
        });
        return;
      }
      const chord = chordFromKeyboardEvent(event);
      if (chord === null) {
        if (!["Meta", "Control", "Alt", "Shift"].includes(event.key)) {
          event.preventDefault();
          store.trigger.announced({
            announcement: m.settings_layout_a_shortcut_needs_at_least_one_modifier_key(
              {},
              { locale: getLocale() }
            ),
          });
        }
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      const commandId = recording;
      const desired = { ...section.config.globalShortcuts, [commandId]: chord };
      const expectedRevision = section.revision;
      store.trigger.recordingStopped();
      store.trigger.errorCleared();
      void commit(withExpectedRevisionOption({ globalShortcuts: desired }, expectedRevision))
        .then(() => {
          store.trigger.conflictDismissed();
          store.trigger.announced({
            announcement: m.settings_layout_global_hotkey_set_to_shortcut_label(
              {
                shortcut_label: String(shortcutLabel(chord)),
              },
              { locale: getLocale() }
            ),
          });
        })
        .catch((cause: unknown) => {
          if (cause instanceof WindowManagerSettingsError && cause.code === "shortcut_conflict") {
            store.trigger.conflictSet({
              announcement: m.settings_layout_shortcut_label_is_already_used_by_another_command(
                {
                  shortcut_label: String(shortcutLabel(chord)),
                },
                { locale: getLocale() }
              ),
              conflict: withExpectedRevisionOption(
                { commandId, chord, owner: cause.owner ?? "", desired },
                expectedRevision
              ),
            });
            return;
          }
          store.trigger.errorSet({
            error:
              cause instanceof Error
                ? cause.message
                : m.settings_layout_unable_to_save_the_global_hotkey({}, { locale: getLocale() }),
          });
        });
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [commit, recording, section.config.globalShortcuts, section.revision, store]);

  return {
    recording,
    announcement,
    error,
    conflict,
    saving: mutations.saving,
    start: commandId => {
      store.trigger.started({
        announcement: m.settings_layout_press_the_keys_you_want({}, { locale }),
        commandId,
      });
    },
    overwrite: () => {
      if (conflict === null) return;
      store.trigger.errorCleared();
      void commit(
        withExpectedRevisionOption(
          { globalShortcuts: conflict.desired, overwrite: true },
          conflict.expectedRevision
        )
      )
        .then(() => {
          store.trigger.conflictDismissed();
          store.trigger.announced({
            announcement: m.settings_layout_global_hotkey_moved_to_command_id(
              { command_id: conflict.commandId },
              { locale }
            ),
          });
        })
        .catch((cause: unknown) => {
          store.trigger.errorSet({
            error:
              cause instanceof Error
                ? cause.message
                : m.settings_layout_unable_to_move_the_global_hotkey({}, { locale }),
          });
        });
    },
    dismissConflict: () => store.trigger.conflictDismissed(),
  };
}
