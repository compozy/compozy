/** The pages of a part as the content that a view reads. */
import type { PanelPart } from "../../types";
import { toActivityPage, toTeamPairs } from "./activity";
import type { TeamMessage } from "./conversation-types";
import type { TeamPartContent, TeamPartKind } from "./part-types";
import type { PartEntry } from "./parts";
import type { TeamActivityPage } from "./activity-types";
import type { TeamLane } from "./types";
import { type WireContext } from "./wire";
import { wireMemberDetail } from "./wire-detail";
import { mediaImages, wireMessages } from "./wire-feed";

/** An answer proves that the program has parts. */
const PARTS: WireContext = { parts: true };

function joinActivity(pages: readonly PanelPart[]): TeamActivityPage {
  const views = pages.map(page => toActivityPage(page.blocks));
  const lanes = new Map<string, TeamLane>();
  for (const lane of views.flatMap(view => view.lanes)) lanes.set(lane.id, lane);
  return {
    // Each page is older than the page before it.
    from: views.at(-1)?.from,
    lanes: [...lanes.values()],
    spans: views.flatMap(view => view.spans),
    marks: views.flatMap(view => view.marks),
  };
}

function joinMessages(pages: readonly PanelPart[]): readonly TeamMessage[] {
  return pages.flatMap(page =>
    wireMessages(
      page.blocks?.find(block => block.type === "feed"),
      PARTS
    )
  );
}

const CONTENT: {
  [K in TeamPartKind]: (pages: readonly PanelPart[]) => TeamPartContent[K] | undefined;
} = {
  text: pages => ({
    text: pages.map(page => page.text ?? "").join(""),
    images: pages.flatMap(page => mediaImages(page.media)),
  }),
  member: pages => wireMemberDetail(pages.at(-1)?.blocks, PARTS),
  activity: joinActivity,
  pairs: pages =>
    toTeamPairs(
      pages.flatMap(page => page.blocks?.find(block => block.type === "graph")?.edges ?? [])
    ),
  notes: joinMessages,
  // Each page is older than the page before it.
  talk: pages => joinMessages([...pages].reverse()),
};

/** Markdown breaks when a chunk is absent, so a text waits for its last chunk. */
export function partContent<K extends TeamPartKind>(
  kind: K,
  entry: Pick<PartEntry, "pages" | "status"> | undefined
): TeamPartContent[K] | undefined {
  if (!entry || entry.pages.length === 0) return undefined;
  if (kind === "text" && entry.status !== "ready") return undefined;
  return CONTENT[kind](entry.pages);
}
