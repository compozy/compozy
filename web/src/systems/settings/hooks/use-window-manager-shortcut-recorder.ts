import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent } from "react";
import { useSelector, useStore } from "@xstate/store-react";

import {
  chordFromKeyboardEvent,
  findShortcutConflicts,
  shortcutLabel,
  WindowManagerSettingsError,
  withoutRetiredShortcuts,
  type ShortcutConflict,
  type WindowManagerSettingsSection,
  type WindowManagerShortcutMap,
} from "@/systems/os";

import { withExpectedRevisionOption } from "../lib/revision";
import { withCommandReset } from "../lib/window-manager-shortcut-rows";
import {
  shortcutRecorderLogic,
  type ShortcutRecorderConflict,
  type ShortcutRecorderMode,
} from "../stores/window-manager-shortcut-recorder-store";
import type { WindowManagerBindingMutations } from "./use-window-manager-binding-mutations";

export type { ShortcutRecorderConflict };

export interface ShortcutRecorderModel {
  recording: string | null;
  recordingMode: ShortcutRecorderMode | null;
  announcement: string;
  conflict: ShortcutRecorderConflict | null;
  conflicts: readonly ShortcutConflict[];
  error: string | null;
  saving: boolean;
  start: (commandId: string, mode?: ShortcutRecorderMode) => void;
  cancel: () => void;
  overwrite: () => void;
  dismissConflict: () => void;
  reset: (commandId: string) => void;
  resetAll: () => void;
}

function sameBinding(left: readonly string[], right: readonly string[]): boolean {
  return left.length === right.length && left.every((value, index) => value === right[index]);
}

/**
 * Records chords straight onto the daemon keymap.
 *
 * Nothing here decides whether a chord is free: the daemon owns that judgement
 * and answers a contested capture by naming the command that holds it, so the
 * block the operator reads is the runtime's own (ADR-006). Overwrite re-sends
 * the same map with the transfer authorized, and the loser comes back unbound
 * in the echoed section rather than being predicted here.
 */
export function useWindowManagerShortcutRecorder(
  section: WindowManagerSettingsSection,
  mutations: WindowManagerBindingMutations
): ShortcutRecorderModel {
  const locale = useLocale();

  const store = useStore(shortcutRecorderLogic);
  const activeRecording = useSelector(store, snapshot => snapshot.context.recording);
  const announcement = useSelector(store, snapshot => snapshot.context.announcement);
  const conflict = useSelector(store, snapshot => snapshot.context.conflict);
  const error = useSelector(store, snapshot => snapshot.context.error);
  const overrides = section.config.shortcuts;
  const defaults = section.config.shortcutDefaults;
  const { commit } = mutations;
  const titleFor = (commandId: string) =>
    section.commands.find(command => command.id === commandId)?.title ?? commandId;

  const apply = async (
    desired: WindowManagerShortcutMap,
    commandId: string,
    chord: string,
    expectedRevision: string | undefined
  ) => {
    store.trigger.errorCleared();
    try {
      await commit(withExpectedRevisionOption({ shortcuts: desired }, expectedRevision));
      store.trigger.conflictDismissed();
      store.trigger.announced({
        announcement: m.settings_layout_shortcut_set_to_shortcut_label(
          { shortcut_label: String(shortcutLabel(chord)) },
          { locale }
        ),
      });
    } catch (cause) {
      if (cause instanceof WindowManagerSettingsError && cause.code === "shortcut_conflict") {
        const owner = cause.owner ?? "";
        store.trigger.conflictSet({
          announcement: m.settings_layout_shortcut_label_is_already_used_by_title_for(
            { shortcut_label: String(shortcutLabel(chord)), title_for: String(titleFor(owner)) },
            { locale }
          ),
          conflict: withExpectedRevisionOption(
            { commandId, chord, owner, ownerTitle: titleFor(owner), desired },
            expectedRevision
          ),
        });
        return;
      }
      store.trigger.errorSet({
        error:
          cause instanceof Error
            ? cause.message
            : m.settings_layout_unable_to_save_the_keyboard_shortcut({}, { locale }),
      });
    }
  };

  const onKeyDown = useEffectEvent((event: KeyboardEvent) => {
    if (activeRecording === null) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      store.trigger.cancelled({
        announcement: m.settings_layout_recording_cancelled({}, { locale }),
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
            { locale }
          ),
        });
      }
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    const { commandId, mode } = activeRecording;
    const current =
      mode === "alternate"
        ? (section.config.effectiveShortcuts[commandId] ??
          overrides[commandId] ??
          defaults[commandId] ??
          [])
        : (overrides[commandId] ?? defaults[commandId] ?? []);
    const binding = mode === "alternate" ? [...current, chord] : [chord];
    const deduplicated = [...new Set(binding)];
    const next: Record<string, readonly string[]> = { ...overrides };
    if (sameBinding(deduplicated, defaults[commandId] ?? [])) delete next[commandId];
    else next[commandId] = deduplicated;
    const expectedRevision = section.revision;
    store.trigger.recordingStopped();
    void apply(next, commandId, chord, expectedRevision);
  });

  useEffect(() => {
    if (activeRecording === null) return undefined;

    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [activeRecording]);

  return {
    recording: activeRecording?.commandId ?? null,
    recordingMode: activeRecording?.mode ?? null,
    announcement,
    conflict,
    conflicts: findShortcutConflicts(
      withoutRetiredShortcuts(overrides, locale),
      withoutRetiredShortcuts(defaults, locale),
      locale
    ).filter(entry => entry.kind === "shadowed"),
    error,
    saving: mutations.saving,
    start: (commandId, mode = "replace") => {
      store.trigger.started({
        announcement:
          mode === "alternate"
            ? m.settings_layout_press_an_alternate_shortcut({}, { locale })
            : m.settings_layout_press_the_keys_you_want({}, { locale }),
        commandId,
        mode,
      });
    },
    cancel: () => {
      store.trigger.cancelled({ announcement: "" });
    },
    overwrite: () => {
      if (conflict === null) return;
      const { desired, commandId, chord, ownerTitle, expectedRevision } = conflict;
      store.trigger.errorCleared();
      void commit(
        withExpectedRevisionOption({ shortcuts: desired, overwrite: true }, expectedRevision)
      )
        .then(() => {
          store.trigger.conflictDismissed();
          store.trigger.announced({
            announcement: m.settings_layout_shortcut_label_moved_to_title_for_owner_title(
              {
                shortcut_label: String(shortcutLabel(chord)),
                title_for: String(titleFor(commandId)),
                owner_title: ownerTitle,
              },
              { locale }
            ),
          });
        })
        .catch((cause: unknown) => {
          store.trigger.errorSet({
            error:
              cause instanceof Error
                ? cause.message
                : m.settings_layout_unable_to_move_the_shortcut({}, { locale }),
          });
        });
    },
    dismissConflict: () => store.trigger.conflictDismissed(),
    reset: commandId => {
      store.trigger.errorCleared();
      void commit(
        withExpectedRevisionOption(
          { shortcuts: withCommandReset(overrides, commandId) },
          section.revision
        )
      )
        .then(() =>
          store.trigger.announced({
            announcement: m.settings_layout_shortcut_restored_to_its_default({}, { locale }),
          })
        )
        .catch((cause: unknown) => {
          store.trigger.errorSet({
            error:
              cause instanceof Error
                ? cause.message
                : m.settings_layout_unable_to_restore_the_shortcut({}, { locale }),
          });
        });
    },
    resetAll: () => {
      store.trigger.errorCleared();
      void commit(withExpectedRevisionOption({ shortcuts: {} }, section.revision))
        .then(() =>
          store.trigger.announced({
            announcement: m.settings_layout_every_shortcut_restored_to_its_default({}, { locale }),
          })
        )
        .catch((cause: unknown) => {
          store.trigger.errorSet({
            error:
              cause instanceof Error
                ? cause.message
                : m.settings_layout_unable_to_restore_the_shortcuts({}, { locale }),
          });
        });
    },
  };
}
