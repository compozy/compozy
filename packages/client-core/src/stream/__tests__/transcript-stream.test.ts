// Suite: transcript stream connection and availability (UT-062, US-013)
// Invariant: a source-side `session.moved` event closes the stream in the moved state with the
// target computer; a 404 reads as gone; a reopened stream reads as reconnecting until an event.
// Boundary IN: stream cursor helpers, move event parsing, and the transcript stream reducer.
// Boundary OUT: the SSE transport (web EventSource, phone bridge stream).

import { describe, expect, it } from "vitest";

import { entriesSessionMoveEvents, parseSessionMoveEvent } from "../session-move-events";
import { numberFromEventID, parseStreamPayload } from "../stream-cursor";
import { INITIAL_TRANSCRIPT_STREAM_STATE, reduceTranscriptStream } from "../transcript-stream";

function movedEntry(role: "source" | "target") {
  return {
    message: {
      parts: [
        {
          type: "data-compozy-event",
          data: {
            type: "session.moved",
            raw: {
              move_id: "mv-1",
              role,
              source: { computer_id: "cmp_a", computer_name: "devbox", session_id: "sess-a" },
              target: { computer_id: "cmp_b", computer_name: "studio", session_id: "sess-b" },
            },
          },
        },
      ],
    },
  };
}

describe("stream cursor", () => {
  it("Should read SSE IDs and JSON payloads defensively", () => {
    expect(numberFromEventID(" 42 ")).toBe(42);
    expect(numberFromEventID("")).toBeNull();
    expect(numberFromEventID(undefined)).toBeNull();
    expect(parseStreamPayload<{ a: number }>('{"a":1}')).toEqual({ a: 1 });
    expect(parseStreamPayload("not json")).toBeNull();
    expect(parseStreamPayload("  ")).toBeNull();
  });
});

describe("reduceTranscriptStream", () => {
  it("UT-062: Should map a session_moved event to the moved state with the target computer name", () => {
    const moveEvents = entriesSessionMoveEvents([movedEntry("source")]);
    const live = reduceTranscriptStream(INITIAL_TRANSCRIPT_STREAM_STATE, { type: "event" });

    const next = reduceTranscriptStream(live, { type: "event", moveEvents });

    expect(next).toEqual({
      connection: "closed",
      availability: {
        kind: "moved",
        computerId: "cmp_b",
        computerName: "studio",
        sessionId: "sess-b",
      },
    });
    expect(reduceTranscriptStream(next, { type: "event" })).toBe(next);
  });

  it("Should keep the target copy available when the session arrived here", () => {
    const moveEvents = entriesSessionMoveEvents([movedEntry("target")]);
    const next = reduceTranscriptStream(INITIAL_TRANSCRIPT_STREAM_STATE, {
      type: "event",
      moveEvents,
    });

    expect(next).toEqual({ connection: "live", availability: { kind: "available" } });
  });

  it("Should show reconnecting on a drop and gone on a 404", () => {
    const live = reduceTranscriptStream(INITIAL_TRANSCRIPT_STREAM_STATE, { type: "event" });
    const dropped = reduceTranscriptStream(live, { type: "error" });
    expect(dropped.connection).toBe("reconnecting");
    expect(reduceTranscriptStream(dropped, { type: "open" }).connection).toBe("reconnecting");
    expect(reduceTranscriptStream(live, { type: "open" }).connection).toBe("reconnecting");
    expect(reduceTranscriptStream(INITIAL_TRANSCRIPT_STREAM_STATE, { type: "open" })).toBe(
      INITIAL_TRANSCRIPT_STREAM_STATE
    );

    const refused = reduceTranscriptStream(dropped, { type: "refused", status: 503 });
    expect(refused.connection).toBe("reconnecting");

    const gone = reduceTranscriptStream(dropped, {
      type: "refused",
      status: 404,
      code: "session_not_found",
    });
    expect(gone).toMatchObject({ connection: "closed", availability: { kind: "gone" } });
  });

  it("Should return the same state for an action that changes nothing", () => {
    const live = reduceTranscriptStream(INITIAL_TRANSCRIPT_STREAM_STATE, { type: "event" });
    const arrived = entriesSessionMoveEvents([movedEntry("target")]);
    expect(reduceTranscriptStream(live, { type: "event" })).toBe(live);
    expect(reduceTranscriptStream(live, { type: "event", moveEvents: arrived })).toBe(live);

    const dropped = reduceTranscriptStream(live, { type: "error" });
    expect(reduceTranscriptStream(dropped, { type: "error" })).toBe(dropped);
    expect(reduceTranscriptStream(dropped, { type: "open" })).toBe(dropped);
    expect(reduceTranscriptStream(dropped, { type: "refused", status: 503 })).toBe(dropped);
    expect(reduceTranscriptStream(dropped, { type: "event" })).toEqual(live);
  });

  it("Should ignore unrelated and unreadable event parts", () => {
    expect(parseSessionMoveEvent({ type: "clarify", raw: {} })).toBeNull();
    expect(parseSessionMoveEvent({ type: "session.moved", raw: "bad" })).toBeNull();
    expect(entriesSessionMoveEvents([{ message: { parts: [{ type: "text" }] } }])).toEqual([]);
  });
});
