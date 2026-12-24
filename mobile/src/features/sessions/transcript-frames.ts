import {
  applyTranscriptDelta,
  applyTranscriptSnapshot,
  entriesSessionMoveEvents,
  reduceTranscriptStream,
  transcriptFrameCanApply,
  type TranscriptPages,
  type TranscriptStreamState,
} from "@compozy/client-core";

import type { TranscriptFrame, TranscriptMessage } from "@/data/sessions";

import { shareLoadedEntries } from "./share-equal";

export interface AppliedFrames {
  pages: TranscriptPages<TranscriptMessage> | undefined;
  stream: TranscriptStreamState;
  /** The user messages of the applied frames, also when a later frame replaced their rows. */
  received: ReadonlySet<string>;
  /** A frame belongs to another history, such as after a rewind. It and the later ones are out. */
  otherHistory: boolean;
}

/**
 * Applies frames in the order of their arrival. Each one is checked against the pages that the
 * frame before it left. No frame applies after the one that moves the session away.
 */
export function applyTranscriptFrames(
  loaded: TranscriptPages<TranscriptMessage> | undefined,
  current: TranscriptStreamState,
  frames: readonly TranscriptFrame[]
): AppliedFrames {
  let pages = loaded;
  let stream = current;
  const received = new Set<string>();
  for (const frame of frames) {
    const payload = frame.kind === "snapshot" ? frame.snapshot : frame.delta;
    if (!transcriptFrameCanApply(pages, payload)) {
      return { pages, stream, received, otherHistory: true };
    }
    const entries = shareLoadedEntries(pages, payload.entries);
    pages =
      frame.kind === "snapshot"
        ? applyTranscriptSnapshot(pages, { ...frame.snapshot, entries }, frame.cursor)
        : applyTranscriptDelta(pages, { ...frame.delta, entries }, frame.cursor);
    for (const { message } of payload.entries) {
      if (message.role === "user") received.add(message.id);
    }
    const moveEvents = entriesSessionMoveEvents(payload.entries);
    stream = reduceTranscriptStream(stream, { type: "event", moveEvents });
    if (stream.availability.kind !== "available") break;
  }
  return { pages, stream, received, otherHistory: false };
}
