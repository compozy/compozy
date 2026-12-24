/** Messages and images, from the feeds and the media blocks of the tree. */
import type { PanelBlock, PanelItem, PanelMedia } from "../../types";
import { citationText } from "../panel-citations";
import { toMessageKind } from "./activity";
import type {
  TeamConversation,
  TeamFeedEntry,
  TeamMessage,
  TeamReceipt,
  TeamReceiptState,
} from "./conversation-types";
import type { TeamImage } from "./types";
import { blocksOf, partRef, textOf, timeOf, type WireContext } from "./wire";

const IMAGE_BLOCKS: ReadonlySet<string> = new Set(["media_strip", "compare"]);

function imageOf(media: PanelMedia, original?: string, before?: string): TeamImage {
  return {
    id: media.asset,
    title: media.caption ?? "",
    asset: media.asset,
    original: original || undefined,
    before: before || undefined,
    member: media.meta || undefined,
    at: timeOf(media.time),
  };
}

/** The images of one message, in the order of the program. */
export function mediaImages(media: readonly PanelMedia[] | undefined): readonly TeamImage[] {
  return (media ?? []).map(entry => imageOf(entry));
}

/**
 * All images of a set of blocks. A series shows one screen over time, so its last image is the
 * result and its first one is the state before. The results come first.
 */
export function wireImages(blocks: readonly PanelBlock[] | undefined): readonly TeamImage[] {
  const results: TeamImage[] = [];
  const steps: TeamImage[] = [];
  for (const block of blocksOf(blocks, "images", IMAGE_BLOCKS)) {
    if (block.type === "compare") {
      if (!block.after) continue;
      const image = imageOf(block.after, undefined, block.before?.asset);
      results.push({ ...image, title: image.title || block.title || "" });
      continue;
    }
    for (const { items, originals, title } of block.series ?? []) {
      const last = items.length - 1;
      for (let index = last; index >= 0; index -= 1) {
        const media = items[index];
        if (!media) continue;
        const before = index === last && last > 0 ? originals?.[0] || items[0]?.asset : undefined;
        const image = imageOf(media, originals?.[index], before);
        (index === last ? results : steps).push({ ...image, title: image.title || title });
      }
    }
  }
  // Two blocks can show the same image. One key needs one image.
  const seen = new Set<string>();
  return [...results, ...steps].filter(image => !seen.has(image.id) && seen.add(image.id));
}

const RECEIPT_STATES: ReadonlySet<string> = new Set<TeamReceiptState>([
  "waiting",
  "waiting_for_resume",
  "read",
  "not_notified",
  "not_confirmed",
  "not_delivered",
]);

function receiptsOf(item: PanelItem): readonly TeamReceipt[] {
  return (item.receipts ?? []).map(({ name, state, cause }) => ({
    member: name,
    state: RECEIPT_STATES.has(state) ? (state as TeamReceiptState) : "unknown",
    cause: cause?.detail || cause?.code,
  }));
}

function messageOf(item: PanelItem, context: WireContext): TeamMessage | undefined {
  if (typeof item.number !== "number") return undefined;
  const body = textOf({ ...item, text: item.text || citationText(item) }, context);
  return {
    type: "message",
    number: item.number,
    at: timeOf(item.time),
    from: item.author ?? "",
    fromPanel: item.via === "panel" || undefined,
    to: item.to ?? [],
    kind: toMessageKind(item.kind),
    open: item.status === "open" || undefined,
    headline: item.headline || body.text.trim().split("\n", 1)[0] || "",
    body,
    replyTo: item.reply_to || undefined,
    receipts: receiptsOf(item),
    images: mediaImages(item.media),
  };
}

function feedEntryOf(item: PanelItem, context: WireContext): TeamFeedEntry | undefined {
  if (item.kind !== "fold") return messageOf(item, context);
  const first = item.first ?? 0;
  const last = item.last ?? first;
  return {
    type: "notes",
    id: item.id || `${first}-${last}`,
    count: item.count ?? 0,
    first,
    last,
    part: partRef(item.part, context),
  };
}

export function wireMessages(
  block: PanelBlock | undefined,
  context: WireContext
): readonly TeamMessage[] {
  return (block?.items ?? []).flatMap(item => messageOf(item, context) ?? []);
}

export function wireConversation(
  block: PanelBlock | undefined,
  context: WireContext,
  composer?: PanelBlock
): TeamConversation | undefined {
  if (!block) return undefined;
  const { first = 0, last = 0, total = 0, has_earlier = false } = block.window ?? {};
  return {
    feedId: block.id ?? "",
    entries: (block.items ?? []).flatMap(item => feedEntryOf(item, context) ?? []),
    first,
    last,
    total,
    hasEarlier: has_earlier,
    // The program labels its way back to the newest message only when the page ends before it.
    newer: Boolean(block.label),
    unreadFrom: block.unread_from ?? undefined,
    filters: (block.filters ?? []).map(filter => filter.id),
    composer: composer?.submit ? composer : undefined,
  };
}
