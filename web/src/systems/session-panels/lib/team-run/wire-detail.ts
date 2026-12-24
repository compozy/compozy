/** The member view of a part. */
import type { PanelBlock } from "../../types";
import type { TeamMemberDetail } from "./part-types";
import { blockOf, blocksOf, LIST_BLOCKS, textOf, type WireContext } from "./wire";
import { wireImages, wireMessages } from "./wire-feed";
import { wireAttention, wireTeam } from "./wire-members";

/** The form stands in the row of the member. */
function modelFormOf(blocks: readonly PanelBlock[] | undefined): PanelBlock | undefined {
  const rows = blocksOf(blocks, "member", LIST_BLOCKS).flatMap(block =>
    (block.groups ?? []).flatMap(group => group.rows)
  );
  return rows.flatMap(row => row.detail ?? []).find(block => block.type === "form");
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
    modelForm: modelFormOf(blocks),
  };
}
