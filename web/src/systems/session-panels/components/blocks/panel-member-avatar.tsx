// Deep import: the agent barrel reaches the session barrel, which hosts this system, so a barrel
// edge here would close a cycle.
import { AgentMark } from "@/systems/agent/components/agent-mark";

/** Member identity in panel blocks: the generated agent avatar seeded by the name (`_uiux.md`). */
export function PanelMemberAvatar({ name, size = 20 }: { name: string; size?: number }) {
  return (
    <AgentMark
      appearance={{ avatar: "generated", seed: name }}
      label={name}
      state="unknown"
      size={size}
    />
  );
}
