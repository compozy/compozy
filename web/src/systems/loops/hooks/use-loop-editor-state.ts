import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/loops";
import { useCallback } from "react";
import { useSelector } from "@xstate/store-react";
import {
  retainedDraftKey,
  retainedEditorDraft,
  useRetainedEditorDraft,
  type RetainedDraftPolicy,
} from "@/systems/agent";
import { useStoreBinding } from "@/hooks/use-store-binding";

import type { EditorEdge, EditorNode } from "../lib/codec";
import { isBlockingIssue } from "../lib/loop-editor-lint";
import type { NodeFieldEdit } from "../lib/loop-editor-draft";
import type { PaletteItem } from "../lib/loop-palette";
import type { LoopDefinition, LoopDetail, ValidateLoopResult } from "../types";
import {
  createLoopEditorLogic,
  type LoopEditorState,
  type LoopEditorSidebarTab,
  type LoopEditorView,
  type LoopPositionAnnotation,
} from "./loop-editor-store";

export type { LoopEditorSidebarTab, LoopEditorView };

const draftPolicy: RetainedDraftPolicy<LoopEditorState> = {
  isDirty: state => state.isDirty || state.positionsDirty,
  isBusy: state =>
    state.pendingPositionsGeneration !== null || state.pendingPublishGeneration !== null,
  idle: state => ({
    ...state,
    automaticValidationRevision: null,
    pendingPositionsGeneration: null,
    pendingPublishGeneration: null,
    pendingValidationGeneration: null,
  }),
};

export function useLoopEditorState(scopeKey: string) {
  const locale = useLocale();
  const draftKey = retainedDraftKey("loop-editor", scopeKey);
  const { store, replace } = useStoreBinding(scopeKey, () =>
    createLoopEditorLogic(retainedEditorDraft<LoopEditorState>(draftKey)).createStore(undefined)
  );
  const { forget } = useRetainedEditorDraft(draftKey, store, draftPolicy, replace);
  const context = useSelector(store, state => state.context);
  const hasPendingEdits = useCallback(
    () => draftPolicy.isDirty(store.getSnapshot().context),
    [store]
  );
  let publishError = context.publishError;
  if (context.publishFailureKind === "rejected") {
    const errorCount = context.publishRejectedIssues.filter(isBlockingIssue).length;
    publishError = m.loops_publish_rejected_errorcount_issue_value_to_resolve(
      { errorCount, value: errorCount === 1 ? "" : "s" },
      { locale }
    );
  } else if (context.publishFailureKind === "transport" && !publishError) {
    publishError = m.loops_failed_to_publish_loop({}, { locale });
  }

  return {
    guard: {
      dirty: draftPolicy.isDirty(context),
      hasPendingEdits,
      resourceKey: draftKey,
      revision: `${context.structuralRevision}:${context.positionsGeneration}`,
      onDiscard: forget,
    },
    baseDefinition: context.baseDefinition,
    busy:
      context.pendingPositionsGeneration !== null ||
      context.pendingPublishGeneration !== null ||
      context.pendingValidationGeneration !== null,
    saving:
      context.pendingPositionsGeneration !== null || context.pendingPublishGeneration !== null,
    edges: context.edges,
    isDirty: context.isDirty,
    initializedSourceKey: context.initializedSourceKey,
    lint: context.lint,
    nodes: context.nodes,
    positionsDirty: context.positionsDirty,
    publishError,
    publishFailureKind: context.publishFailureKind,
    publishRejectedIssues: context.publishRejectedIssues,
    publishRejectedDockStale: context.publishRejectedDockStale,
    selectedNodeId: context.selectedNodeId,
    selectionSeq: context.selectionSeq,
    sidebarTab: context.sidebarTab,
    store,
    structuralRevision: context.structuralRevision,
    validateFailed: context.validateFailed,
    view: context.view,
    addNode: (item: PaletteItem, position?: { x: number; y: number }) =>
      store.trigger.nodeAdded({ item, position }),

    addNodeWithEdge: (item: PaletteItem, position: { x: number; y: number }, source: string) =>
      store.trigger.nodeAddedWithEdge({ item, position, source }),
    deleteNodes: (nodeIds: string[]) => store.trigger.nodesDeleted({ nodeIds }),
    pasteNodes: (edges: EditorEdge[], nodes: EditorNode[], selectedNodeId: string) =>
      store.trigger.nodesPasted({ edges, nodes, selectedNodeId }),
    applyGraphEdges: (edges: EditorEdge[], structureChanged: boolean) =>
      store.trigger.graphEdgesApplied({ edges, structureChanged }),
    applyGraphNodes: (nodes: EditorNode[], positionsChanged: boolean, structureChanged: boolean) =>
      store.trigger.graphNodesApplied({ nodes, positionsChanged, structureChanged }),
    applyLayout: (nodes: EditorNode[]) => store.trigger.layoutApplied({ nodes }),
    changeContract: (definition: LoopDefinition | null) =>
      store.trigger.contractFieldChanged({ definition }),
    changeNodeField: (nodes: EditorNode[], edges?: EditorEdge[]) =>
      store.trigger.nodeFieldChanged({ nodes, edges }),
    editNodeFields: (nodeId: string, edits: NodeFieldEdit[]) =>
      store.trigger.nodeFieldsEdited({ nodeId, edits }),
    connectNodes: (edges: EditorEdge[]) => store.trigger.connectionCreated({ edges }),
    initialize: (
      definition: LoopDefinition,
      edges: EditorEdge[],
      nodes: EditorNode[],
      sourceKey?: string
    ) => store.trigger.draftInitialized({ definition, edges, nodes, sourceKey }),
    renameNode: (edges: EditorEdge[], nodes: EditorNode[], selectedNodeId: string) =>
      store.trigger.nodeRenamed({ edges, nodes, selectedNodeId }),
    requestPositionsSave: (execute: (annotations: LoopPositionAnnotation[]) => Promise<unknown>) =>
      store.trigger.positionsSaveRequested({ execute }),
    requestPublish: (
      execute: (definition: LoopDefinition, expectedVersion: number | null) => Promise<LoopDetail>
    ) => store.trigger.publishRequested({ execute }),
    requestValidation: (
      execute: (definition: LoopDefinition) => Promise<ValidateLoopResult>,
      notifyFailure: boolean
    ) => store.trigger.validationRequested({ execute, notifyFailure }),
    selectNode: (id: string | null, reveal = false) =>
      store.trigger.nodeSelectionChanged({ id, reveal }),
    selectSidebarTab: (tab: LoopEditorSidebarTab) => store.trigger.sidebarTabSelected({ tab }),
    selectView: (view: LoopEditorView) => store.trigger.viewSelected({ view }),
  };
}
