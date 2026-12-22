import {
  flattenTranscriptMessages,
  type SessionTranscriptData,
} from "../src/systems/session/lib/session-transcript-query";
import type { NormalizedSessionTranscriptEntry as Entry } from "../src/systems/session/types";
import { measure } from "./runtime-measure";

// An older revision has these functions in the web query module, not in the shared package.
const webTranscript = "../src/systems/session/lib/session-transcript-query";
const { applyTranscriptDelta, flattenTranscriptEntries }: typeof import("@compozy/client-core") =
  await import("@compozy/client-core").catch(() => import(webTranscript));

const repository = await import("../src/systems/session/lib/session-thread-repository");
// Exercise the same full read as the live tail hook on each revision.
const readThread =
  repository.threadMessagesForTranscript ??
  ((data: SessionTranscriptData) =>
    repository.toReadonlyThreadMessages(flattenTranscriptMessages(data)));

function entry(start: number, sequence = start): Entry {
  return {
    start_sequence: start,
    sequence,
    message: {
      id: `msg-${start}`,
      role: start % 6 === 0 ? "user" : "assistant",
      parts: [{ type: "text", text: `Message ${start}, revision ${sequence}` }],
    },
  };
}

function transcript(count: number): SessionTranscriptData {
  const pages = Array.from({ length: count }, (_, page) => {
    const end = (count - page) * 200;
    return {
      entries: Array.from({ length: 200 }, (_, i) => entry(end - 199 + i)),
      cursor: end,
      max_sequence: end,
      epoch: 1,
      generation: 1,
      has_older: end > 200,
      limit: 200,
    };
  });
  return { pages, pageParams: pages.map(() => undefined) };
}

for (const count of [1, 10]) {
  const data = transcript(count);
  const end = count * 200;
  const delta = {
    session_id: "chat",
    generation: 1,
    epoch: 1,
    cursor: end + 1,
    max_sequence: end + 1,
    has_more: false,
    entries: [entry(end, end + 1)],
  };
  const batch = {
    ...delta,
    cursor: end + 8,
    max_sequence: end + 8,
    entries: Array.from({ length: 8 }, (_, i) => entry(end - 3 + i, end + 1 + i)),
  };
  measure(`transcript/reread/${end}`, 500, () => readThread(data).length);
  measure(`transcript/replace-and-project/${end}`, 100, () => {
    const next = applyTranscriptDelta(data, { ...delta, entries: [entry(end, end + 1)] }, end + 1);
    return readThread(next).length;
  });
  measure(`transcript/batch-and-flatten/${end}`, 200, () => {
    const next = applyTranscriptDelta(data, batch, end + 8);
    const entries = flattenTranscriptEntries(next);
    return entries.length + entries.at(-1)!.sequence;
  });
}
