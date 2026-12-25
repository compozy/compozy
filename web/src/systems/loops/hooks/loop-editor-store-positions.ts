import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { notifyUser } from "@/lib/user-feedback";

import type {
  LoopEditorEnqueue,
  LoopEditorEvents,
  LoopEditorState,
} from "./loop-editor-store-contracts";

export const loopEditorPositionTransitions = {
  positionsSaveFailed: (
    current: LoopEditorState,
    event: LoopEditorEvents["positionsSaveFailed"],
    enqueue: LoopEditorEnqueue
  ) => {
    if (
      current.scopeGeneration !== event.scopeGeneration ||
      current.pendingPositionsGeneration !== event.generation
    ) {
      return;
    }
    enqueue.effect(() =>
      notifyUser({
        message: m.loops_could_not_save_node_positions_try_again({}, { locale: getLocale() }),
        tone: "error",
      })
    );
    return { ...current, pendingPositionsGeneration: null };
  },
  positionsSaveRequested: (
    current: LoopEditorState,
    event: LoopEditorEvents["positionsSaveRequested"],
    enqueue: LoopEditorEnqueue
  ) => {
    if (!current.positionsDirty || current.pendingPositionsGeneration !== null) return;
    const generation = current.positionsGeneration;
    const scopeGeneration = current.scopeGeneration;
    const annotations = current.nodes.map(node => ({
      node_id: node.id,
      x: Math.round(node.position.x),
      y: Math.round(node.position.y),
    }));
    enqueue.effect(({ trigger }) => {
      void (async () => {
        try {
          await event.execute(annotations);
          trigger.positionsSaveSucceeded({ generation, scopeGeneration });
        } catch {
          trigger.positionsSaveFailed({ generation, scopeGeneration });
        }
      })();
    });
    return { ...current, pendingPositionsGeneration: generation };
  },
  positionsSaveSucceeded: (
    current: LoopEditorState,
    event: LoopEditorEvents["positionsSaveSucceeded"]
  ) => {
    if (
      current.scopeGeneration !== event.scopeGeneration ||
      current.pendingPositionsGeneration !== event.generation
    ) {
      return;
    }
    return {
      ...current,
      pendingPositionsGeneration: null,
      positionsDirty:
        current.positionsGeneration === event.generation ? false : current.positionsDirty,
    };
  },
};
