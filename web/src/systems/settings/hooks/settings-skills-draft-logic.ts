import { createStoreLogic } from "@xstate/store";

import type { SettingsSkillsSection } from "@/systems/settings";

type SkillsConfig = SettingsSkillsSection["config"];
export type SkillsSaveKind = "disabled" | "policy" | "sources";

const SAVE_KINDS: readonly SkillsSaveKind[] = ["disabled", "policy", "sources"];

export type SkillsDraftUpdate =
  | SkillsConfig
  | null
  | ((current: SkillsConfig | null) => SkillsConfig | null);

export type SkillsDraftFlow = {
  baseline: SkillsConfig | null;
  sectionRevision: string | undefined;
  baseRevisions: Record<SkillsSaveKind, string | undefined>;
  hasBaseRevision: Record<SkillsSaveKind, boolean>;
  editVersions: Record<SkillsSaveKind, number>;
  scopeGeneration: number;
  draft: SkillsConfig | null;
  key: string;
  labels: Record<SkillsSaveKind, string | null>;
  nextAttempt: number;
  pending: Record<SkillsSaveKind, number | null>;
};

interface SkillsDraftInput {
  baseline: SkillsConfig | null;
  sectionRevision?: string;
  key: string;
  previous?: SkillsDraftFlow;
}

function emptyBaseRevisions(): Record<SkillsSaveKind, string | undefined> {
  return { disabled: undefined, policy: undefined, sources: undefined };
}

function emptyHasBaseRevision(): Record<SkillsSaveKind, boolean> {
  return { disabled: false, policy: false, sources: false };
}

function initialEditVersions(): Record<SkillsSaveKind, number> {
  return { disabled: 0, policy: 0, sources: 0 };
}

function sameConfig(left: SkillsConfig | null, right: SkillsConfig | null): boolean {
  return JSON.stringify(left) === JSON.stringify(right);
}

function isKindDirty(
  draft: SkillsConfig | null,
  baseline: SkillsConfig | null,
  kind: SkillsSaveKind
): boolean {
  if (draft === null || baseline === null) return false;
  if (kind === "disabled") {
    return (
      JSON.stringify(draft.disabled_skills ?? []) !== JSON.stringify(baseline.disabled_skills ?? [])
    );
  }
  if (kind === "sources") {
    return (
      JSON.stringify(draft.sources ?? []) !== JSON.stringify(baseline.sources ?? []) ||
      JSON.stringify(draft.custom_sources ?? []) !== JSON.stringify(baseline.custom_sources ?? [])
    );
  }
  return (
    draft.enabled !== baseline.enabled ||
    draft.poll_interval !== baseline.poll_interval ||
    JSON.stringify(draft.allowed_marketplace_hooks ?? []) !==
      JSON.stringify(baseline.allowed_marketplace_hooks ?? [])
  );
}

/**
 * A save only advances the baseline for the fields it wrote. Folding the whole
 * response in would silently accept another section's unsaved draft as saved.
 */
function mergeSavedSkillsBaseline(
  current: SkillsConfig | null,
  saved: SkillsConfig,
  kind: SkillsSaveKind
): SkillsConfig {
  if (current === null) return saved;
  if (kind === "disabled") {
    return { ...current, disabled_skills: saved.disabled_skills };
  }
  if (kind === "sources") {
    return { ...current, sources: saved.sources, custom_sources: saved.custom_sources };
  }
  return {
    ...current,
    enabled: saved.enabled,
    poll_interval: saved.poll_interval,
    allowed_marketplace_hooks: saved.allowed_marketplace_hooks,
  };
}

function mergeDraftWithNextBaseline(
  previousDraft: SkillsConfig | null,
  previousBaseline: SkillsConfig | null,
  nextBaseline: SkillsConfig | null
): SkillsConfig | null {
  if (nextBaseline === null) return null;
  if (previousDraft === null || previousBaseline === null) return nextBaseline;
  let merged: SkillsConfig = { ...nextBaseline };
  for (const kind of SAVE_KINDS) {
    if (isKindDirty(previousDraft, previousBaseline, kind)) {
      merged = mergeSavedSkillsBaseline(merged, previousDraft, kind);
    }
  }
  return merged;
}

function nextKindRevisionsForDraft(
  nextDraft: SkillsConfig | null,
  baseline: SkillsConfig | null,
  sectionRevision: string | undefined,
  previousRevisions: Record<SkillsSaveKind, string | undefined>,
  previousHas: Record<SkillsSaveKind, boolean>
) {
  const baseRevisions = emptyBaseRevisions();
  const hasBaseRevision = emptyHasBaseRevision();
  for (const kind of SAVE_KINDS) {
    if (!isKindDirty(nextDraft, baseline, kind)) continue;
    baseRevisions[kind] = previousHas[kind] ? previousRevisions[kind] : sectionRevision;
    hasBaseRevision[kind] = true;
  }
  return { baseRevisions, hasBaseRevision };
}

function createSkillsDraftFlow(input: SkillsDraftInput): SkillsDraftFlow {
  const previous = input.previous;
  if (!previous || previous.key !== input.key) {
    return {
      baseline: input.baseline,
      sectionRevision: input.sectionRevision,
      baseRevisions: emptyBaseRevisions(),
      hasBaseRevision: emptyHasBaseRevision(),
      editVersions: initialEditVersions(),
      scopeGeneration: (previous?.scopeGeneration ?? 0) + 1,
      draft: input.baseline,
      key: input.key,
      labels: { disabled: null, policy: null, sources: null },
      nextAttempt: previous?.nextAttempt ?? 0,
      pending: { disabled: null, policy: null, sources: null },
    };
  }
  const nextDraft = mergeDraftWithNextBaseline(previous.draft, previous.baseline, input.baseline);
  const { baseRevisions, hasBaseRevision } = nextKindRevisionsForDraft(
    nextDraft,
    input.baseline,
    input.sectionRevision,
    previous.baseRevisions,
    previous.hasBaseRevision
  );
  return {
    ...previous,
    baseline: input.baseline,
    sectionRevision: input.sectionRevision,
    baseRevisions,
    hasBaseRevision,
    draft: nextDraft,
  };
}

export function shouldRebindSkillsDraft(
  context: SkillsDraftFlow,
  baseline: SkillsConfig | null,
  key: string,
  sectionRevision?: string
): boolean {
  if (context.key !== key) return true;
  if (Object.values(context.pending).some(attempt => attempt !== null)) return false;
  return !sameConfig(context.baseline, baseline) || context.sectionRevision !== sectionRevision;
}

function readResultRevision(result: unknown): string | undefined {
  if (result == null || typeof result !== "object") return undefined;
  const rev = Reflect.get(result, "revision");
  return typeof rev === "string" && rev.trim() !== "" ? rev.trim() : undefined;
}

/** Scoped skills draft workflow; switching the server scope atomically replaces the baseline. */
export const settingsSkillsDraftLogic = createStoreLogic({
  context: (input: SkillsDraftInput): SkillsDraftFlow => createSkillsDraftFlow(input),
  on: {
    draftChanged: (context, event: { update: SkillsDraftUpdate }) => {
      const nextDraft =
        typeof event.update === "function" ? event.update(context.draft) : event.update;
      const { baseRevisions, hasBaseRevision } = nextKindRevisionsForDraft(
        nextDraft,
        context.baseline,
        context.sectionRevision,
        context.baseRevisions,
        context.hasBaseRevision
      );
      const editVersions = { ...context.editVersions };
      for (const kind of SAVE_KINDS) {
        if (isKindDirty(nextDraft, context.draft, kind)) {
          editVersions[kind] += 1;
        }
      }
      return {
        ...context,
        draft: nextDraft,
        baseRevisions,
        hasBaseRevision,
        editVersions,
      };
    },
    kindTouched: (context, event: { kind: SkillsSaveKind }) => ({
      ...context,
      editVersions: {
        ...context.editVersions,
        [event.kind]: context.editVersions[event.kind] + 1,
      },
    }),
    saveFailed: (context, event: { attempt: number; kind: SkillsSaveKind }) =>
      context.pending[event.kind] === event.attempt
        ? { ...context, pending: { ...context.pending, [event.kind]: null } }
        : undefined,
    saveRequested: (
      context,
      event: {
        baseline: SkillsConfig;
        execute: () => Promise<unknown>;
        kind: SkillsSaveKind;
        label: string;
        submittedRevision?: string;
      },
      enqueue
    ) => {
      if (!context.draft || context.pending[event.kind] !== null) return;
      const attempt = context.nextAttempt + 1;
      enqueue.effect(({ trigger }) => {
        void (async () => {
          try {
            const result = await event.execute();
            trigger.saveSucceeded({
              attempt,
              baseline: event.baseline,
              kind: event.kind,
              label: event.label,
              nextRevision: readResultRevision(result),
              submittedRevision: event.submittedRevision,
            });
          } catch {
            trigger.saveFailed({ attempt, kind: event.kind });
          }
        })();
      });
      return {
        ...context,
        nextAttempt: attempt,
        pending: { ...context.pending, [event.kind]: attempt },
      };
    },
    saveSucceeded: (
      context,
      event: {
        attempt: number;
        baseline: SkillsConfig;
        kind: SkillsSaveKind;
        label: string;
        nextRevision: string | undefined;
        submittedRevision?: string;
      }
    ) => {
      if (context.pending[event.kind] !== event.attempt) return undefined;
      const nextBaseline = mergeSavedSkillsBaseline(context.baseline, event.baseline, event.kind);
      const nextSectionRevision = event.nextRevision ?? context.sectionRevision;
      const baseRevisions = { ...context.baseRevisions };
      const hasBaseRevision = { ...context.hasBaseRevision };
      for (const kind of SAVE_KINDS) {
        if (!isKindDirty(context.draft, nextBaseline, kind)) {
          baseRevisions[kind] = undefined;
          hasBaseRevision[kind] = false;
          continue;
        }
        if (kind === event.kind) {
          // Newer edits to the same group arrived while saving; advance their base revision.
          baseRevisions[kind] = nextSectionRevision;
          hasBaseRevision[kind] = true;
          continue;
        }
        // Only advance another dirty group when this save itself moved from that exact same base
        // revision (no competing writer intervened). After a Reapply from a newer server revision,
        // other unsaved groups keep their original base revision so their save still detects conflicts.
        if (
          event.submittedRevision !== undefined &&
          context.hasBaseRevision[kind] &&
          context.baseRevisions[kind] === event.submittedRevision
        ) {
          baseRevisions[kind] = nextSectionRevision;
        }
      }
      return {
        ...context,
        baseline: nextBaseline,
        sectionRevision: nextSectionRevision,
        baseRevisions,
        hasBaseRevision,
        labels: { ...context.labels, [event.kind]: event.label },
        pending: { ...context.pending, [event.kind]: null },
      };
    },
  },
});
