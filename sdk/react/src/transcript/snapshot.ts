import type { TranscriptBlock } from "@compozy/extension-sdk/transcript";
import { createElement } from "react";
import type { ReactElement } from "react";
import { LegacyRoot } from "react-reconciler/constants.js";

import type { HostContainer } from "../host-types.js";
import { updateViewContainer, viewReconciler } from "../reconciler.js";
import { ViewRuntimeContext } from "../runtime-context.js";
import type { ViewRuntime } from "../runtime-context.js";
import { serializeTranscript } from "./serializer.js";

const noop = (): void => undefined;

/**
 * Renders a transcript component once for its persisted snapshot. Handler actions need a live
 * frame, so the snapshot leaves them out. The tree unmounts before the block returns.
 */
export function renderTranscriptSnapshot(element: ReactElement): TranscriptBlock {
  const container: HostContainer = { children: [], onCommit: noop };
  let failure: { error: unknown } | undefined;
  const root = viewReconciler.createContainer(
    container,
    LegacyRoot,
    null,
    false,
    null,
    "compozy-component-",
    (error: unknown) => {
      failure = { error };
    },
    noop,
    noop,
    noop,
    null
  );
  const controller = new AbortController();
  const runtime: ViewRuntime = {
    signal: controller.signal,
    navigation: { push: noop, pop: noop, popToRoot: noop },
    enqueueEffect: noop,
  };
  try {
    updateViewContainer(createElement(ViewRuntimeContext, { value: runtime }, element), root);
    if (failure) throw failure.error;
    return serializeTranscript(container.children, null);
  } finally {
    controller.abort(new DOMException("Snapshot rendered", "AbortError"));
    updateViewContainer(null, root);
  }
}
