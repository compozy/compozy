import type { ViewFrame } from "@compozy/extension-sdk";
import type { TranscriptBlock } from "@compozy/extension-sdk/transcript";

import type { ViewFrameFormat } from "../frame-format.js";
import { serializeTranscript } from "./serializer.js";

/**
 * Frames of a live transcript component: the first frame carries the `block`, and each patch
 * replaces `/root`. The daemon owns the footer, so a patch never touches it.
 */
export const TRANSCRIPT_FRAME_FORMAT: ViewFrameFormat = {
  serialize(children, handlers) {
    const block = serializeTranscript(children, handlers);
    return { document: block, handlers: handlers.activeIDs() };
  },
  full(document) {
    return { block: document as NonNullable<ViewFrame["block"]> };
  },
  replace(document) {
    return { op: "replace", path: "/root", value: (document as TranscriptBlock).root as never };
  },
};
