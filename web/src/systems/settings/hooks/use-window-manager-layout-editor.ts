import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_layout";
import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";

import { useStoreBinding } from "@/hooks/use-store-binding";

import {
  applyWindowManagerLayout,
  convertWindowManagerLayoutDocument,
} from "../adapters/window-manager-layouts-api";
import {
  LAYOUT_FILE_CONVERSION,
  type LayoutConversionMessages,
  layoutConversionError,
  readLayoutFile,
  SAVED_LAYOUT_CONVERSION,
} from "../lib/window-manager-layout-import";
import { windowManagerLayoutDocumentToWire } from "../lib/window-manager-layout-schema";
import {
  windowManagerLayoutFingerprint,
  windowManagerLayoutReviewOptions,
} from "../lib/window-manager-layout-query";
import type {
  WindowManagerLayoutDocument,
  WindowManagerLayoutPreview,
  WindowManagerLayoutProfileSource,
  WindowManagerLayoutState,
} from "../lib/window-manager-layout-types";
import { windowManagerKeys } from "@/systems/os";

interface ReviewedLayout {
  fingerprint: string;
  preview: WindowManagerLayoutPreview;
}

export type WindowManagerLayoutEditorPhase =
  | "baseline"
  | "draft"
  | "dirty"
  | "saving"
  | "conflict"
  | "error";

export interface WindowManagerLayoutEditorStoreInput {
  initial: WindowManagerLayoutState;
  ownerKey?: string;
  previous?: WindowManagerLayoutEditorStoreContext;
}

interface WindowManagerLayoutEditorStoreContext {
  baseline: WindowManagerLayoutDocument;
  baselineFingerprint: string;
  draft: WindowManagerLayoutDocument;
  error: Error | null;
  operation: number;
  ownerKey: string;
  phase: WindowManagerLayoutEditorPhase;
  revision: number;
}

type WindowManagerLayoutEditorStoreEvents = {
  applyFailed: { error: Error; fingerprint: string; operation: number; revision: number };
  applyRequested: {
    execute: (revision: number, draft: WindowManagerLayoutDocument) => Promise<void>;
  };
  applySucceeded: { fingerprint: string; operation: number; revision: number };
  draftChanged: { draft: WindowManagerLayoutDocument };
  importFailed: { error: Error };
  resetRequested: {};
};

function baselineContext(
  initial: WindowManagerLayoutState,
  ownerKey: string
): WindowManagerLayoutEditorStoreContext {
  const baseline = structuredClone(initial.document);
  return {
    baseline,
    baselineFingerprint: windowManagerLayoutFingerprint(baseline),
    draft: structuredClone(baseline),
    error: null,
    operation: 0,
    ownerKey,
    phase: "baseline",
    revision: initial.revision,
  };
}

function reconcileLayoutEditorContext(
  previous: WindowManagerLayoutEditorStoreContext,
  initial: WindowManagerLayoutState,
  ownerKey: string
): WindowManagerLayoutEditorStoreContext {
  if (previous.ownerKey !== ownerKey) return baselineContext(initial, ownerKey);
  if (initial.revision < previous.revision) return previous;
  const baseline = structuredClone(initial.document);
  const baselineFingerprint = windowManagerLayoutFingerprint(baseline);
  if (
    initial.revision === previous.revision &&
    baselineFingerprint === previous.baselineFingerprint
  ) {
    return previous;
  }
  const clean = windowManagerLayoutFingerprint(previous.draft) === previous.baselineFingerprint;
  const draft = clean ? structuredClone(baseline) : previous.draft;
  return {
    ...previous,
    baseline,
    baselineFingerprint,
    draft,
    error: null,
    phase: windowManagerLayoutFingerprint(draft) === baselineFingerprint ? "baseline" : "dirty",
    revision: initial.revision,
  };
}

function isCurrentDraft(
  context: WindowManagerLayoutEditorStoreContext,
  revision: number,
  fingerprint: string
): boolean {
  return (
    context.revision === revision && windowManagerLayoutFingerprint(context.draft) === fingerprint
  );
}

function isConflictError(error: Error): boolean {
  return Reflect.get(error, "status") === 409;
}

export const windowManagerLayoutEditorLogic = createStoreLogic<
  WindowManagerLayoutEditorStoreContext,
  WindowManagerLayoutEditorStoreEvents,
  never,
  WindowManagerLayoutEditorStoreInput
>({
  context: input =>
    input.previous
      ? reconcileLayoutEditorContext(input.previous, input.initial, input.ownerKey ?? "")
      : baselineContext(input.initial, input.ownerKey ?? ""),
  on: {
    applyFailed: (
      context,
      event: { error: Error; fingerprint: string; operation: number; revision: number }
    ) => {
      if (
        context.operation !== event.operation ||
        !isCurrentDraft(context, event.revision, event.fingerprint)
      ) {
        return;
      }
      return {
        ...context,
        error: event.error,
        phase: isConflictError(event.error) ? "conflict" : "error",
      };
    },
    applyRequested: (context, event, enqueue) => {
      if (context.phase === "saving") return;
      const draft = structuredClone(context.draft);
      const fingerprint = windowManagerLayoutFingerprint(draft);
      const operation = context.operation + 1;
      const revision = context.revision;
      enqueue.effect(async ({ trigger }) => {
        try {
          await event.execute(revision, draft);
          trigger.applySucceeded({ fingerprint, operation, revision });
        } catch (cause) {
          const error =
            cause instanceof Error
              ? cause
              : new Error(
                  m.settings_layout_unable_to_apply_the_layout_9({}, { locale: getLocale() })
                );
          trigger.applyFailed({ error, fingerprint, operation, revision });
        }
      });
      return { ...context, error: null, operation, phase: "saving" };
    },
    applySucceeded: (
      context,
      event: { fingerprint: string; operation: number; revision: number }
    ) => {
      if (
        context.operation !== event.operation ||
        !isCurrentDraft(context, event.revision, event.fingerprint)
      ) {
        return;
      }
      return { ...context, error: null, phase: "draft" };
    },
    draftChanged: (context, event: { draft: WindowManagerLayoutDocument }) => ({
      ...context,
      draft: event.draft,
      error: null,
      phase: "dirty",
    }),
    importFailed: (context, event: { error: Error }) => ({
      ...context,
      error: event.error,
      phase: "error",
    }),
    resetRequested: context => ({
      ...context,
      draft: structuredClone(context.baseline),
      error: null,
      phase: "baseline",
    }),
  },
});

export function useWindowManagerLayoutEditor(
  workspaceId: string,
  profileId: string,
  initial: WindowManagerLayoutState
) {
  const locale = useLocale();

  const initialFingerprint = windowManagerLayoutFingerprint(initial.document);
  const bindingKey = `${workspaceId}\u0000${profileId}`;
  const { store } = useStoreBinding(
    bindingKey,
    () => windowManagerLayoutEditorLogic.createStore({ initial, ownerKey: bindingKey }),
    previous =>
      windowManagerLayoutEditorLogic.createStore({
        initial,
        ownerKey: bindingKey,
        previous: previous.getSnapshot().context,
      }),
    (current, nextBindingKey) => {
      if (current.key !== nextBindingKey) return true;
      const previousContext = current.store.getSnapshot().context;
      const baselineChanged =
        initial.revision > previousContext.revision ||
        (initial.revision === previousContext.revision &&
          initialFingerprint !== previousContext.baselineFingerprint);
      return previousContext.phase !== "saving" && baselineChanged;
    }
  );
  const context = useSelector(store, snapshot => snapshot.context);
  const queryClient = useQueryClient();

  const fingerprint = windowManagerLayoutFingerprint(context.draft);
  const dirty = fingerprint !== context.baselineFingerprint;
  const review = useQuery(
    windowManagerLayoutReviewOptions(workspaceId, profileId, context.revision, context.draft)
  );

  const applyMutation = useMutation({
    mutationFn: async ({
      candidate,
      revision,
    }: {
      candidate: WindowManagerLayoutDocument;
      revision: number;
    }) => {
      await applyWindowManagerLayout(workspaceId, profileId, revision, candidate);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: windowManagerKeys.snapshot(workspaceId, profileId),
      });
    },
  });
  const requestApply = () =>
    store.trigger.applyRequested({
      execute: async (revision, candidate) => {
        await applyMutation.mutateAsync({ candidate, revision });
      },
    });

  const updateDraft = (draft: WindowManagerLayoutDocument) => store.trigger.draftChanged({ draft });
  /** Takes one edit from `window-manager-layout-mutations`; a refused edit returns the draft itself. */
  const edit = (next: WindowManagerLayoutDocument) => {
    if (next !== context.draft) updateDraft(next);
  };
  const loadSequence = useRef(0);
  /**
   * A load owns the draft it started from: its result is dropped once a later load began or the
   * draft changed (an edit, a reset, a newer baseline), so a slow answer never replaces newer work.
   */
  const beginLoad = () => {
    loadSequence.current += 1;
    const sequence = loadSequence.current;
    const startedFrom = store.getSnapshot().context.draft;
    return () =>
      sequence === loadSequence.current && store.getSnapshot().context.draft === startedFrom;
  };
  /**
   * Any accepted version goes to the daemon, and the editor edits the version 6 it returns. Every
   * failure reaches the review bar in product wording, never as engine text.
   */
  const loadWire = async (
    read: () => Promise<Readonly<Record<string, unknown>>>,
    messages: LayoutConversionMessages
  ) => {
    const stillCurrent = beginLoad();
    try {
      const wire = await read();
      const converted = await convertWindowManagerLayoutDocument(workspaceId, profileId, wire);
      if (stillCurrent()) updateDraft({ ...converted, workspaceId });
    } catch (cause) {
      if (stillCurrent()) {
        store.trigger.importFailed({ error: layoutConversionError(cause, messages, locale) });
      }
    }
  };
  const importDocument = (file: File) =>
    loadWire(() => readLayoutFile(file), LAYOUT_FILE_CONVERSION);
  /** A saved layout opens as is, or — saved before tabs and splits — converted by the daemon. */
  const loadSource = async (source: WindowManagerLayoutProfileSource) => {
    if (source.kind === "current") {
      loadSequence.current += 1;
      updateDraft({ ...structuredClone(source.document), workspaceId });
      return;
    }
    await loadWire(async () => source.wire, SAVED_LAYOUT_CONVERSION);
  };

  const currentReview = review.data?.fingerprint === fingerprint ? review.data : null;
  const reviewed: ReviewedLayout | null = currentReview?.preview
    ? { fingerprint, preview: currentReview.preview }
    : null;
  return {
    apply: { mutate: requestApply },
    dirty,
    draft: context.draft,
    /** The draft as a layout document file: wire form, which import, `layout apply` and `layout validate` read. */
    exportDocument: () => windowManagerLayoutDocumentToWire(context.draft),
    edit,
    importDocument,
    importError: context.phase === "error" ? (context.error?.message ?? null) : null,
    mutationError: context.error ?? review.error ?? applyMutation.error,
    phase: context.phase,
    reset: () => store.trigger.resetRequested(),
    review,
    reviewed,
    reviewCurrent: reviewed !== null,
    revision: context.revision,
    loadSource,
    updateDraft,
    validation: currentReview?.validation ?? null,
  };
}

export type WindowManagerLayoutEditorModel = ReturnType<typeof useWindowManagerLayoutEditor>;
