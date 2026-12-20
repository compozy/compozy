import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
// Live transcript components (`_spec.md` "Live data flow"): the one wire → view mapping of a
// live frame. The first frame carries the whole `block`; later frames carry a `block` or an
// RFC 6902 `patch` to the previous one. The daemon owns the footer, so the snapshot's footer
// always wins over the frame.

import type { TranscriptBlock } from "@compozy/ui";

import { applyJSONPatch } from "@/lib/json-patch";

import type { SessionComponentLiveFrame } from "../adapters/session-component-live-api";
import { isRecord } from "./timeline-message-parts";

/** The current live frame of a card: frame actions run against this `view_session` + `revision`. */
export interface ComponentLiveFrame {
  viewSession: string;
  revision: string;
  block: TranscriptBlock;
  /** The declarative action ids the daemon allows at this revision. */
  actionIds: readonly string[];
}

/** The frame a frame-authority action addresses: `POST …/actions/{id}` with these two values. */
export type ComponentLiveFrameRef = Pick<ComponentLiveFrame, "viewSession" | "revision">;

/** The current frame of a live card and its event route: what the card's actions address. */
export interface ComponentLiveActions {
  frame: ComponentLiveFrame;
  /** Sends a `handler` action as a live event. Rejects when the daemon refuses the event. */
  sendHandler: (handler: string) => Promise<void>;
}

/**
 * The block after a frame. A patch needs the frame it follows: a gap or an unreadable result
 * throws, and the caller reopens the live session to get a whole block again.
 */
export function applyComponentLiveFrame(
  current: ComponentLiveFrame | null,
  frame: SessionComponentLiveFrame,
  footer: string | undefined,
  locale: Locale = getLocale()
): ComponentLiveFrame {
  let document: unknown;
  if (frame.block) {
    document = frame.block;
  } else if (frame.patch && current && frame.patch.from === current.revision) {
    document = applyJSONPatch(current.block, frame.patch.ops, locale);
  } else {
    throw new Error(
      m.transcript_status_the_live_component_sent_a_patch_without_its({}, { locale })
    );
  }
  if (!isRecord(document) || document.block !== "v1" || !isRecord(document.root)) {
    throw new Error(m.transcript_status_the_live_component_frame_is_not_a_v1({}, { locale }));
  }
  const block = { ...document, footer } as unknown as TranscriptBlock;
  if (footer === undefined) delete block.footer;
  return {
    viewSession: frame.view_session,
    revision: frame.revision,
    block,
    actionIds: frame.available_action_ids,
  };
}
