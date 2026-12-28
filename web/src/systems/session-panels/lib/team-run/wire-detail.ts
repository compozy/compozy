/** The member view of a part. */
import type { PanelBlock } from "../../types";
import type { TeamEarlierSessions, TeamMemberDetail } from "./part-types";
import { blockOf, blocksOf, countOf, LIST_BLOCKS, textOf, timeOf, type WireContext } from "./wire";
import { wireImages, wireMessages } from "./wire-feed";
import { wireAttention, wireTeam } from "./wire-members";

/** The form stands in the row of the member. */
function modelFormOf(blocks: readonly PanelBlock[] | undefined): PanelBlock | undefined {
  const rows = blocksOf(blocks, "member", LIST_BLOCKS).flatMap(block =>
    (block.groups ?? []).flatMap(group => group.rows)
  );
  return rows.flatMap(row => row.detail ?? []).find(block => block.type === "form");
}

/** The program sends the newest session first. */
function earlierSessionsOf(
  blocks: readonly PanelBlock[] | undefined
): TeamEarlierSessions | undefined {
  const block = blockOf(blocks, "sessions", "list");
  if (!block) return undefined;
  const rows = (block.groups ?? []).flatMap(group => group.rows);
  return {
    title: block.title ?? "",
    text: block.text ?? "",
    sessions: rows.map(row => ({
      id: row.id,
      sessionId: row.session_id || undefined,
      title: row.title,
      endedAt: timeOf(row.since),
      tokens: countOf(row.tokens),
    })),
  };
}

/** Nothing when the part has no row of a member. */
export function wireMemberDetail(
  blocks: readonly PanelBlock[] | undefined,
  context: WireContext
): TeamMemberDetail | undefined {
  const member = wireTeam(blocks, context, "member")?.members[0];
  if (!member) return undefined;
  const brief = blockOf(blocks, "brief", "text");
  const result = blockOf(blocks, "result", "text");
  return {
    member,
    needs: wireAttention(blocks, [member]),
    brief: brief && textOf(brief, context),
    result: result && textOf(result, context),
    messages: wireMessages(blockOf(blocks, "messages", "feed"), context),
    images: wireImages(blocks),
    earlier: earlierSessionsOf(blocks),
    modelForm: modelFormOf(blocks),
  };
}
