import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useEffect, useEffectEvent, useState } from "react";
import { toast } from "@compozy/ui";

import { definitionToGraph } from "../lib/codec";
import { editorDefinitionFromLoop } from "../lib/loop-editor-definition";
import { layoutEditorGraph } from "../lib/loop-editor-layout";
import type { LoopDetail } from "../types";
import type { useLoopEditorState } from "./use-loop-editor-state";
import type { useLoop, useLoopAnnotations } from "./use-loops";

interface UseLoopEditorSynchronizationOptions {
  annotationsQuery: ReturnType<typeof useLoopAnnotations>;
  initializedSourceKey: string | null;
  loopQuery: ReturnType<typeof useLoop>;
  name: string;
  onPublished?: (loop: LoopDetail) => void;
  store: ReturnType<typeof useLoopEditorState>["store"];
  workspaceId: string;
}

export function useLoopEditorSynchronization({
  annotationsQuery,
  initializedSourceKey,
  loopQuery,
  name,
  onPublished,
  store,
  workspaceId,
}: UseLoopEditorSynchronizationOptions) {
  const handlePublished = useEffectEvent((loop: LoopDetail) => onPublished?.(loop));

  useEffect(() => {
    const loop = loopQuery.data;
    if (!loop || annotationsQuery.isLoading) return;
    const definition = editorDefinitionFromLoop(loop);
    const key = `${workspaceId}:${name}:${loop.source}`;
    if (initializedSourceKey === key) return;
    const graph = definitionToGraph(definition);
    const nodes = layoutEditorGraph(graph.nodes, graph.edges, annotationsQuery.data ?? []);
    store.trigger.draftInitialized({ definition, edges: graph.edges, nodes, sourceKey: key });
  }, [
    loopQuery.data,
    annotationsQuery.data,
    annotationsQuery.isLoading,
    workspaceId,
    name,
    initializedSourceKey,
    store,
  ]);

  useEffect(() => {
    store.trigger.annotationsStatusObserved({
      failed: annotationsQuery.isError,
      notify: () =>
        toast.error(
          m.loops_could_not_load_saved_node_positions_using_auto({}, { locale: getLocale() })
        ),
    });
  }, [annotationsQuery.isError, store]);

  // Navigate after React has removed the blocker for the published revision.
  const [completion, setCompletion] = useState<{ store: typeof store; loop: LoopDetail } | null>(
    null
  );
  useEffect(() => {
    if (completion?.store === store) handlePublished(completion.loop);
  }, [completion, store]);
  useEffect(() => {
    const published = store.on("publishCompleted", event =>
      setCompletion({ store, loop: event.loop })
    );
    return () => published.unsubscribe();
  }, [store]);

  useEffect(() => () => store.trigger.lifecycleDisposed(), [store]);
}
