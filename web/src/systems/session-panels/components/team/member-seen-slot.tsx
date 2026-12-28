import type { MemberSeenProps } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

/** The place of Mark as seen in a team view. The panel container supplies the action. */
export function MemberSeenSlot(props: MemberSeenProps) {
  return usePanelBlockHost().renderMemberSeen?.(props) ?? null;
}
