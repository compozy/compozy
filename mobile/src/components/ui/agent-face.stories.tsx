import {
  AGENT_CHARACTER_IDS,
  type AgentAppearance,
  type AgentCharacterId,
} from "@compozy/client-core/identity";
import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { AgentFace, type AgentFaceState } from "./agent-face";
import { Text } from "./text";

const STATES: AgentFaceState[] = [
  "working",
  "needs-you",
  "failed",
  "paused",
  "idle",
  "starting",
  "unknown",
];

const NAMES = ["analyst", "release-watch", "ledger", "frontend", "checker", "docs-writer"];

const character = (id: AgentCharacterId, color?: string): AgentAppearance => ({
  version: 1,
  avatar: "character",
  character: id,
  color,
});

const icon = (name: string, color: string, background?: "none"): AgentAppearance => ({
  version: 1,
  avatar: "icon",
  icon: name,
  color,
  background,
});

const meta = {
  title: "Primitives/Agent face",
  component: AgentFace,
  args: { agent: { name: "analyst" }, size: 52 },
} satisfies Meta<typeof AgentFace>;

export default meta;
type Story = StoryObj<typeof meta>;

export const States: Story = {
  render: () => (
    <View className="gap-4">
      {STATES.map(state => (
        <View key={state} className="flex-row items-center gap-3">
          <AgentFace agent={{ name: "analyst" }} size={34} state={state} decorative />
          <Text variant="meta">{state}</Text>
        </View>
      ))}
    </View>
  ),
};

export const Sizes: Story = {
  render: () => (
    <View className="flex-row items-end gap-4">
      {[19, 26, 34, 42, 52, 72].map(size => (
        <AgentFace key={size} agent={{ name: "release-watch" }} size={size} />
      ))}
    </View>
  ),
};

/** Every character, at the size of a session and at the size of a small row. */
export const Characters: Story = {
  render: () => (
    <View className="flex-row flex-wrap gap-3">
      {[...AGENT_CHARACTER_IDS].map((id, index) => (
        <View key={id} className="flex-row items-end gap-1">
          <AgentFace agent={{ name: id, appearance: character(id) }} size={42} />
          <AgentFace
            agent={{ name: id, appearance: character(id) }}
            size={18}
            state={STATES[index % STATES.length]}
          />
        </View>
      ))}
    </View>
  ),
};

export const CharacterStates: Story = {
  render: () => (
    <View className="gap-4">
      {STATES.map(state => (
        <View key={state} className="flex-row items-center gap-3">
          <AgentFace
            agent={{ name: "a", appearance: character("robots/bolt") }}
            size={34}
            state={state}
            decorative
          />
          <AgentFace
            agent={{ name: "a", appearance: character("people/chef", "#2aa8a8") }}
            size={18}
            state={state}
            decorative
          />
          <Text variant="meta">{state}</Text>
        </View>
      ))}
    </View>
  ),
};

/** What an agent can save: a color, an icon, an emoji, each with or without its plate. */
export const Appearances: Story = {
  render: () => (
    <View className="flex-row flex-wrap gap-4">
      <AgentFace agent={{ name: "general" }} size={42} />
      <AgentFace
        agent={{
          name: "analyst",
          appearance: { version: 1, avatar: "generated", seed: "analyst~2", color: "#2aa8a8" },
        }}
        size={42}
      />
      <AgentFace agent={{ name: "a", appearance: icon("compass", "#2aa8a8") }} size={42} />
      <AgentFace agent={{ name: "a", appearance: icon("rocket", "#e56aa2", "none") }} size={42} />
      <AgentFace agent={{ name: "a", appearance: icon("not-an-icon", "#4ea7fc") }} size={42} />
      <AgentFace
        agent={{
          name: "a",
          appearance: { version: 1, avatar: "emoji", emoji: "🦊", color: "#e8b04a" },
        }}
        size={42}
      />
    </View>
  ),
};

/** One list draws fifty faces at row size. */
export const FiftyFaces: Story = {
  render: () => (
    <View className="flex-row flex-wrap gap-3">
      {Array.from({ length: 50 }, (_, index) => (
        <AgentFace
          key={index}
          agent={{ name: `${NAMES[index % NAMES.length]}-${index}` }}
          size={19}
          state={STATES[index % STATES.length]}
        />
      ))}
    </View>
  ),
};
