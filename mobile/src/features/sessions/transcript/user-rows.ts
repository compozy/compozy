import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import type { TranscriptMessage } from "@/data/sessions";

import { eventOf, eventRow, type Place, type Steer } from "./event-model";
import { parseMoveArrival } from "./move-arrival";
import { componentOf, messageMetadata, receivedRow, wakeRow } from "./session-message-model";
import type { TranscriptAttachment, TranscriptRow } from "./transcript-rows";
import { instantOf, isRecord, type UnknownRecord } from "./values";

const ATTACHMENT_URI = /^compozy:\/\/session-attachments\/([^/?#]+)$/;

function attachmentsOf(
  message: TranscriptMessage,
  metadata: UnknownRecord,
  locale: Locale
): TranscriptAttachment[] {
  const sizes = new Map(
    (Array.isArray(metadata.attachments) ? metadata.attachments : [])
      .filter(isRecord)
      .map(item => [String(item.id), item])
  );
  const sizeOf = (value: unknown) => (typeof value === "number" && value > 0 ? value : null);
  return message.parts.flatMap(part => {
    const id = part.type === "file" ? ATTACHMENT_URI.exec(part.url ?? "")?.[1] : undefined;
    if (!id) return [];
    const size = sizes.get(id);
    return [
      {
        id,
        name: part.filename || m.mobile_transcript_attachment({}, { locale }),
        width: sizeOf(size?.width),
        height: sizeOf(size?.height),
        isImage: part.mediaType?.startsWith("image/") ?? false,
      },
    ];
  });
}

function steerFact(steer: Steer | null, locale: Locale): string | null {
  if (!steer) return null;
  if (steer.superseded) return m.mobile_transcript_fact_superseded({}, { locale });
  if (steer.kind === "steer") return m.mobile_transcript_fact_steered({}, { locale });
  return steer.kind === "interrupt" ? m.mobile_transcript_fact_interrupted({}, { locale }) : null;
}

/** The rows of a message to the agent. The user, another session, or CompozyOS can send one. */
export function userRows(
  message: TranscriptMessage,
  steer: Steer | null,
  locale: Locale
): TranscriptRow[] {
  const metadata = messageMetadata(message);
  if (isRecord(metadata.synthetic)) {
    const wake = wakeRow(metadata.synthetic, message.id, locale);
    return wake ? [wake] : [];
  }
  const fullText = message.parts
    .filter(part => part.type === "text")
    .map(part => part.text ?? "")
    .join("\n")
    .trim();
  const arrival = parseMoveArrival(fullText);
  const text = arrival?.rest ?? fullText;
  const rows: TranscriptRow[] = [];
  if (arrival) {
    const key = `${message.id}:arrival`;
    rows.push({ kind: "notice", key, tone: "info", text: arrival.facts, count: 1, event: key });
  }
  const received = receivedRow(metadata, message.id, {
    text,
    steer: steerFact(steer, locale),
    locale,
  });
  if (received) return [...rows, received];
  const attachments = attachmentsOf(message, metadata, locale);
  if (!text && attachments.length === 0) return rows;
  rows.push({
    kind: "user",
    key: message.id,
    messageId: message.id,
    text,
    attachments,
    sentAt: instantOf(metadata.timestamp),
    steer,
    via: componentOf(metadata),
  });
  return rows;
}

/** A system message is context for the agent. Only its events and wakes are for the reader. */
export function systemRows(message: TranscriptMessage, place: Place): TranscriptRow[] {
  const { synthetic } = messageMetadata(message);
  if (isRecord(synthetic)) {
    const wake = wakeRow(synthetic, message.id, place.locale);
    return wake ? [wake] : [];
  }
  return message.parts.flatMap((part, index) => {
    const event = eventOf(part);
    const row = event && eventRow(event, `${message.id}:${index}`, place, () => false);
    return row ? [row] : [];
  });
}
