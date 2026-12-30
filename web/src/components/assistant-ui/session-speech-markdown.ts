import {
  MAX_SPEECH_MARKDOWN_CODE_UNITS,
  prepareSpeechMarkdown,
  type SpeechPreparation,
} from "@/systems/session/lib/session-speech-text";
import { speechMessageHasFailure } from "@/systems/session/lib/session-speech-failure";
import { isRecord, toTimelineParts } from "@/systems/session/lib/timeline-message-parts";

import { deriveSessionRows } from "./session-timeline.logic";

const MAX_SPEECH_PARTS = 4096;

/** Speech eligibility must not re-project or parse an unbounded response during render. */
function exceedsSpeechBudget(content: readonly unknown[]): boolean {
  if (content.length > MAX_SPEECH_PARTS) return true;
  let length = 0;
  for (const part of content) {
    if (isRecord(part) && part.type === "text" && typeof part.text === "string") {
      length += part.text.length;
      if (length > MAX_SPEECH_MARKDOWN_CODE_UNITS) return true;
    }
  }
  return false;
}

/** The UI owns the exact same Markdown block boundaries as the displayed transcript. */
export function prepareAssistantSpeech(message: {
  id?: string;
  content?: unknown;
}): SpeechPreparation {
  const { content } = message;
  if (typeof content === "string") return prepareSpeechMarkdown([content]);
  if (!Array.isArray(content)) return { kind: "empty" };
  try {
    if (exceedsSpeechBudget(content)) return { kind: "too-long" };
    if (speechMessageHasFailure(content)) return { kind: "empty" };
    const blocks = deriveSessionRows(toTimelineParts(message)).flatMap(row =>
      row.kind === "text" && !row.part.parentToolCallId ? [row.part.text] : []
    );
    return prepareSpeechMarkdown(blocks);
  } catch {
    return { kind: "failed" };
  }
}
