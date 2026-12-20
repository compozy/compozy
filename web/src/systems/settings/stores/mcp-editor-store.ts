import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { createStoreLogic } from "@xstate/store";

import { notifyUser } from "@/lib/user-feedback";

import type { SettingsLayeredScope } from "../types";
import type { MCPDraft } from "../lib/mcp-editor-model";
import type {
  SettingsMCPServerEntry,
  SettingsMCPServerTarget,
  SettingsMutationResult,
} from "../types";

export type MCPEditorState =
  | { mode: "closed" }
  | (MCPEditorScopeContext & {
      draft: MCPDraft;
      mode: "create";
    })
  | (MCPEditorScopeContext & {
      draft: MCPDraft;
      entry: SettingsMCPServerEntry;
      mode: "edit";
    });

export interface MCPEditorScopeContext {
  scope: SettingsLayeredScope;
  target: SettingsMCPServerTarget;
  workspaceId?: string;
  profileName?: string;
}

export type MCPEditorFlow = {
  editor: MCPEditorState;
  nextAttempt: number;
  pendingSaveAttempt: number | null;
};

/** Per-editor workflow; vault inventory stays Query-owned and accepted saves run in store effects. */
export const mcpEditorLogic = createStoreLogic<
  MCPEditorFlow,
  {
    editorOpened: { editor: Exclude<MCPEditorState, { mode: "closed" }> };
    draftChanged: { draft: MCPDraft };
    editorDismissed: {};
    saveFailed: { attempt: number };
    saveRequested: {
      execute: () => Promise<SettingsMutationResult>;
      name: string;
    };
    saveSucceeded: { attempt: number; name: string; result: SettingsMutationResult };
    targetChanged: { target: SettingsMCPServerTarget };
    scopeChanged: { scope: SettingsLayeredScope; workspaceId?: string };
  }
>({
  context: (): MCPEditorFlow => ({
    editor: { mode: "closed" },
    nextAttempt: 0,
    pendingSaveAttempt: null,
  }),
  on: {
    editorOpened: (context, event: { editor: Exclude<MCPEditorState, { mode: "closed" }> }) => ({
      ...context,
      editor: event.editor,
      pendingSaveAttempt: null,
    }),
    draftChanged: (context, event: { draft: MCPDraft }) =>
      context.editor.mode === "closed"
        ? undefined
        : { ...context, editor: { ...context.editor, draft: event.draft } },
    editorDismissed: context =>
      context.pendingSaveAttempt === null ? { ...context, editor: { mode: "closed" } } : undefined,
    saveFailed: (context, event: { attempt: number }) =>
      context.pendingSaveAttempt === event.attempt
        ? { ...context, pendingSaveAttempt: null }
        : undefined,
    saveRequested: (context, event, enqueue) => {
      if (context.editor.mode === "closed" || context.pendingSaveAttempt !== null) return;
      const attempt = context.nextAttempt + 1;
      enqueue.effect(({ trigger }) => {
        void (async () => {
          try {
            trigger.saveSucceeded({
              attempt,
              name: event.name,
              result: await event.execute(),
            });
          } catch {
            trigger.saveFailed({ attempt });
          }
        })();
      });
      return { ...context, nextAttempt: attempt, pendingSaveAttempt: attempt };
    },
    saveSucceeded: (context, event, enqueue) => {
      if (context.pendingSaveAttempt !== event.attempt) return;
      enqueue.effect(() =>
        notifyUser({
          message: mcpSaveMessage(event.name, event.result, getLocale()),
          tone: "success",
        })
      );
      return { ...context, editor: { mode: "closed" }, pendingSaveAttempt: null };
    },
    targetChanged: (context, event: { target: SettingsMCPServerTarget }) =>
      context.editor.mode === "closed"
        ? undefined
        : { ...context, editor: { ...context.editor, target: event.target } },
    // Only a new server picks where it lives; an existing one keeps its definition's scope.
    scopeChanged: (context, event: { scope: SettingsLayeredScope; workspaceId?: string }) =>
      context.editor.mode !== "create" || context.pendingSaveAttempt !== null
        ? undefined
        : {
            ...context,
            editor: { ...context.editor, scope: event.scope, workspaceId: event.workspaceId },
          },
  },
});

function mcpSaveMessage(
  name: string,
  result: SettingsMutationResult,
  locale: Locale = getLocale()
): string {
  const target = result.write_target ?? m.settings_mcp_write_target_unavailable({}, { locale });
  if (result.restart_required)
    return m.settings_mcp_saved_name_target_restart_required({ name, target }, { locale });
  return m.settings_mcp_saved_name_target_open_sessions_use_it_from({ name, target }, { locale });
}
