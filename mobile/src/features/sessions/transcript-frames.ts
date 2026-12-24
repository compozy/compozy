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
  for (const frame of frames) {
    const payload = frame.kind === "snapshot" ? frame.snapshot : frame.delta;
    if (!transcriptFrameCanApply(pages, payload)) return { pages, stream, otherHistory: true };
    const entries = shareLoadedEntries(pages, payload.entries);
    pages =
      frame.kind === "snapshot"
        ? applyTranscriptSnapshot(pages, { ...frame.snapshot, entries }, frame.cursor)
        : applyTranscriptDelta(pages, { ...frame.delta, entries }, frame.cursor);
    const moveEvents = entriesSessionMoveEvents(payload.entries);
    stream = reduceTranscriptStream(stream, { type: "event", moveEvents });
    if (stream.availability.kind !== "available") break;
  }
  return { pages, stream, otherHistory: false };
}
