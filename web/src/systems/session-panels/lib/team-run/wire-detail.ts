/** The member view of a part. */
import type { PanelBlock } from "../../types";
import type { TeamMemberDetail } from "./part-types";
import { blockOf, textOf, type WireContext } from "./wire";
import { wireImages, wireMessages } from "./wire-feed";
import { wireAttention, wireTeam } from "./wire-members";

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
  };
}
