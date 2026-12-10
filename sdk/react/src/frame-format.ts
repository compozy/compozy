import type { ViewFrame, ViewPatch } from "@compozy/extension-sdk";

import type { HandlerRegistry } from "./handler-registry.js";
import type { HostChild } from "./host-types.js";
import { serializeView } from "./serializer.js";

type PatchOp = ViewPatch["ops"][number];

export interface SerializedDocument {
  document: unknown;
  handlers: string[];
}

/**
 * How a view renderer turns the committed host tree into frames. A palette view sends a
 * `payload`. A live transcript component sends a `block`. Each patch replaces the whole
 * document the format owns.
 */
export interface ViewFrameFormat {
  serialize(children: HostChild[], handlers: HandlerRegistry): SerializedDocument;
  full(document: unknown): Pick<ViewFrame, "payload" | "block">;
  replace(document: unknown): PatchOp;
}

export const PALETTE_FRAME_FORMAT: ViewFrameFormat = {
  serialize(children, handlers) {
    const serialized = serializeView(children, handlers);
    return { document: serialized.payload, handlers: serialized.handlers };
  },
  full(document) {
    return { payload: document as NonNullable<ViewFrame["payload"]> };
  },
  replace(document) {
    return { op: "replace", path: "", value: document as never };
  },
};
