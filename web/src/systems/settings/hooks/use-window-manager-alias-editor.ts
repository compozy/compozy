import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef } from "react";
import { useSelector, useStore } from "@xstate/store-react";

import {
  WindowManagerSettingsError,
  type WindowManagerAliasMap,
  type WindowManagerSettingsSection,
} from "@/systems/os";

import { withExpectedRevisionOption } from "../lib/revision";
import { aliasEditorLogic, type AliasConflict } from "../stores/window-manager-alias-editor-store";
import type { WindowManagerBindingMutations } from "./use-window-manager-binding-mutations";

export interface AliasCellState {
  value: string;
  problem: string | null;
  saving: boolean;
}

export type { AliasConflict };

export interface AliasEditorModel {
  cell: (commandId: string) => AliasCellState;
  conflict: AliasConflict | null;
  change: (commandId: string, value: string) => void;
  commit: (commandId: string) => void;
  cancel: (commandId: string) => void;
  overwrite: () => void;
  dismissConflict: () => void;
}

function grammarProblem(alias: string): boolean {
  if (alias === "") return false;
  return alias.length > 32 || /\s/.test(alias);
}

/**
 * Inline alias editing against the daemon's alias table.
 *
 * Aliases are unique per workspace, so assigning one that is taken is refused
 * with the current owner named and an explicit transfer offered — the same
 * shape a contested chord takes (US-023.AC-2).
 */
export function useWindowManagerAliasEditor(
  section: WindowManagerSettingsSection,
  mutations: WindowManagerBindingMutations,
  titleFor: (commandId: string) => string
): AliasEditorModel {
  const locale = useLocale();

  const store = useStore(aliasEditorLogic);
  const drafts = useSelector(store, snapshot => snapshot.context.drafts);
  const problems = useSelector(store, snapshot => snapshot.context.problems);
  const conflict = useSelector(store, snapshot => snapshot.context.conflict);
  const aliasesRef = useRef(section.aliases);
  const revisionRef = useRef(section.revision);
  useEffect(() => {
    aliasesRef.current = section.aliases;
    revisionRef.current = section.revision;
  }, [section.aliases, section.revision]);
  const sendTail = useRef<Promise<void> | null>(null);
  const { commit } = mutations;

  const send = async (
    commandId: string,
    desired: WindowManagerAliasMap,
    alias: string,
    expectedRevision: string | undefined
  ) => {
    try {
      const nextSection = await commit(
        withExpectedRevisionOption({ aliases: desired }, expectedRevision)
      );
      aliasesRef.current = nextSection.aliases;
      revisionRef.current = nextSection.revision ?? revisionRef.current;
      store.trigger.draftCleared({ commandId });
      store.trigger.conflictDismissed();
    } catch (cause) {
      if (cause instanceof WindowManagerSettingsError && cause.code === "alias_conflict") {
        const owner = cause.owner ?? "";
        store.trigger.conflictSet({
          conflict: withExpectedRevisionOption(
            { commandId, alias, owner, ownerTitle: titleFor(owner), desired },
            expectedRevision
          ),
        });
        return;
      }
      store.trigger.problemSet({
        commandId,
        problem:
          cause instanceof Error
            ? cause.message
            : m.settings_layout_unable_to_save_the_alias({}, { locale }),
      });
    }
  };

  return {
    cell: commandId => ({
      value: drafts[commandId] ?? aliasesRef.current[commandId] ?? "",
      problem: problems[commandId] ?? null,
      saving: mutations.saving,
    }),
    conflict,
    change: (commandId, value) => {
      store.trigger.draftChanged({
        commandId,
        problem: grammarProblem(value) ? "grammar" : null,
        value,
      });
    },
    commit: commandId => {
      const draft = drafts[commandId];
      if (draft === undefined) return;
      const alias = draft.trim();
      if (grammarProblem(draft)) return;
      const run = async () => {
        if (alias === (aliasesRef.current[commandId] ?? "")) {
          store.trigger.draftCleared({ commandId });
          return;
        }
        const desired: Record<string, string> = { ...aliasesRef.current };
        if (alias === "") delete desired[commandId];
        else desired[commandId] = alias;
        await send(commandId, desired, alias, revisionRef.current);
      };
      const next = (sendTail.current ?? Promise.resolve()).then(run, run);
      sendTail.current = next.then(
        () => undefined,
        () => undefined
      );
      void next;
    },
    cancel: commandId => store.trigger.draftCleared({ commandId }),
    overwrite: () => {
      if (conflict === null) return;
      const { commandId, desired, alias, expectedRevision } = conflict;
      void commit(
        withExpectedRevisionOption({ aliases: desired, overwrite: true }, expectedRevision)
      )
        .then(nextSection => {
          aliasesRef.current = nextSection.aliases;
          revisionRef.current = nextSection.revision ?? revisionRef.current;
          store.trigger.draftCleared({ commandId });
          store.trigger.conflictDismissed();
        })
        .catch((cause: unknown) => {
          store.trigger.problemSet({
            commandId,
            problem:
              cause instanceof Error
                ? cause.message
                : m.settings_layout_unable_to_move_alias({ alias }, { locale }),
          });
        });
    },
    dismissConflict: () => store.trigger.conflictDismissed(),
  };
}
