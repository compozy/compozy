import type { Debugger } from "electron";

import { findFrame, type Frame, type FrameTree } from "./frame-tree";

export interface ReceiverBinding {
  frame_id: string;
  origin: string;
  document_gen: number;
  backend_node_id: number;
}

interface FillHost {
  /** The generation of the document that the frame has now. */
  generation: (frame: Frame) => number;
  current: (frameId: string) => number | undefined;
  /** Throws if the command is not valid now. */
  guard: () => void;
  send: () => Promise<unknown>;
}

const focusedNode =
  "(() => { let node = document.activeElement; while (node?.shadowRoot?.activeElement) node = node.shadowRoot.activeElement; return document.hasFocus() ? node : null })()";

/** Sends a text only while the field that the daemon verified has the focus of its document. */
export async function fillReceiver(
  debug: Debugger,
  method: string | undefined,
  session: string | undefined,
  binding: ReceiverBinding,
  host: FillHost
): Promise<unknown> {
  if (
    method !== "Input.insertText" ||
    !binding.frame_id ||
    !binding.origin ||
    binding.backend_node_id <= 0
  )
    throw new Error("Invalid receiver.");
  const result: { frameTree: FrameTree } = await debug.sendCommand(
    "Page.getFrameTree",
    {},
    session
  );
  const frame = findFrame(result.frameTree, binding.frame_id);
  if (
    !frame ||
    frame.securityOrigin !== binding.origin ||
    host.generation(frame) !== binding.document_gen
  )
    throw new Error("Document changed.");
  const world = await debug.sendCommand(
    "Page.createIsolatedWorld",
    { frameId: frame.id, worldName: "compozy-focus" },
    session
  );
  const active = await debug.sendCommand(
    "Runtime.evaluate",
    { contextId: world.executionContextId, silent: true, expression: focusedNode },
    session
  );
  const objectId = active.result?.objectId;
  if (!objectId) throw new Error("Focus changed.");
  try {
    const { node } = await debug.sendCommand("DOM.describeNode", { objectId }, session);
    host.guard();
    if (
      node.backendNodeId !== binding.backend_node_id ||
      host.current(frame.id) !== binding.document_gen
    )
      throw new Error("Receiver changed.");
    return await host.send();
  } finally {
    await debug.sendCommand("Runtime.releaseObject", { objectId }, session);
  }
}
