import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { createStoreLogic } from "@xstate/store";

import type { SettingsRolesConfig } from "../types";

type RolesDraftFlow = {
  baseline: SettingsRolesConfig | null;
  baselineRevision: string | undefined;
  draftBaseRevision: string | undefined;
  hasDraftBaseRevision: boolean;
  draft: SettingsRolesConfig | null;
  lastAppliedLabel: string | null;
  nextAttempt: number;
  pendingSaveAttempt: number | null;
};

interface RolesDraftInput {
  baseline: SettingsRolesConfig | null;
  baselineRevision?: string;
  lastAppliedLabel: string | null;
}

function readResultRevision(result: unknown): string | undefined {
  if (result == null || typeof result !== "object") return undefined;
  const rev = Reflect.get(result, "revision");
  return typeof rev === "string" && rev.trim() !== "" ? rev.trim() : undefined;
}

/** Per-settings-page draft workflow seeded from the current Query baseline. */
export const settingsRolesDraftLogic = createStoreLogic<
  RolesDraftFlow,
  {
    draftChanged: { draft: SettingsRolesConfig | null };
    draftReset: { baseline: SettingsRolesConfig | null; baselineRevision?: string };
    saveFailed: { attempt: number };
    saveRequested: { execute: () => Promise<unknown> };
    saveSucceeded: { attempt: number; nextRevision?: string };
  },
  never,
  RolesDraftInput
>({
  context: input => ({
    baseline: input.baseline,
    baselineRevision: input.baselineRevision,
    draftBaseRevision: undefined,
    hasDraftBaseRevision: false,
    draft: input.baseline,
    lastAppliedLabel: input.lastAppliedLabel,
    nextAttempt: 0,
    pendingSaveAttempt: null,
  }),
  on: {
    draftChanged: (context, event: { draft: SettingsRolesConfig | null }) => ({
      ...context,
      draft: event.draft,
      draftBaseRevision: context.hasDraftBaseRevision
        ? context.draftBaseRevision
        : context.baselineRevision,
      hasDraftBaseRevision: true,
    }),
    draftReset: (context, event) => ({
      ...context,
      baseline: event.baseline,
      baselineRevision: event.baselineRevision ?? context.baselineRevision,
      draftBaseRevision: undefined,
      hasDraftBaseRevision: false,
      draft: event.baseline,
      pendingSaveAttempt: null,
    }),
    saveFailed: (context, event: { attempt: number }) =>
      context.pendingSaveAttempt === event.attempt
        ? { ...context, pendingSaveAttempt: null }
        : undefined,
    saveRequested: (context, event, enqueue) => {
      if (!context.draft || context.pendingSaveAttempt !== null) return;
      const attempt = context.nextAttempt + 1;
      enqueue.effect(async ({ trigger }) => {
        try {
          const result = await event.execute();
          trigger.saveSucceeded({ attempt, nextRevision: readResultRevision(result) });
        } catch {
          trigger.saveFailed({ attempt });
        }
      });
      return { ...context, nextAttempt: attempt, pendingSaveAttempt: attempt };
    },
    saveSucceeded: (context, event: { attempt: number; nextRevision?: string }) =>
      context.pendingSaveAttempt === event.attempt
        ? {
            ...context,
            baseline: context.draft,
            baselineRevision: event.nextRevision ?? context.baselineRevision,
            draftBaseRevision: undefined,
            hasDraftBaseRevision: false,
            lastAppliedLabel: m.settings_providers_saved_applied_immediately(
              {},
              { locale: getLocale() }
            ),
            pendingSaveAttempt: null,
          }
        : undefined,
  },
});

export function shouldAdoptRolesBaseline(
  context: RolesDraftFlow,
  baseline: SettingsRolesConfig | null,
  baselineRevision?: string
): boolean {
  if (context.pendingSaveAttempt !== null) return false;
  if (sameConfig(context.baseline, baseline) && context.baselineRevision === baselineRevision) {
    return false;
  }
  return sameConfig(context.draft, context.baseline);
}

function sameConfig(left: SettingsRolesConfig | null, right: SettingsRolesConfig | null): boolean {
  return JSON.stringify(left) === JSON.stringify(right);
}
