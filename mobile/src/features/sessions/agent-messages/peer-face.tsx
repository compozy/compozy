import MessagesSquare from "lucide-react-native/icons/messages-square";
import { View } from "react-native";

import { Icon } from "@/components/ui";
import { SessionAgentFace } from "@/features/agents/session-agent-face";

import type { PeerAgent } from "./use-agent-peer";

/** The face of the agent of a session. A session without a known agent has a plain mark. */
export function PeerFace({ agent, size }: { agent: PeerAgent | null; size: number }) {
  if (agent) return <SessionAgentFace {...agent} size={size} state="unknown" decorative />;
  return (
    <View
      className="items-center justify-center rounded-pill bg-surface-2"
      style={{ width: size, height: size }}
    >
      <Icon icon={MessagesSquare} size={Math.round(size * 0.55)} color="muted-foreground" />
    </View>
  );
}
