import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { LimitChangeMarker } from "../limit-change-marker";
import { SessionLimitFallbackChip } from "../session-limit-fallback-chip";

const at = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString();
const from = { provider: "claude", model: "claude-fable-5" };
const to = { provider: "codex", model: "gpt-5.6-sol" };

const meta: Meta<typeof SessionLimitFallbackChip> = {
  title: "systems/session/components/SessionLimitFallbackChip",
  component: SessionLimitFallbackChip,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Composer chip while a reserve model answers in place of the selected one. Its menu returns to the selected model or keeps the reserve model.",
      },
    },
  },
  args: {
    disabled: false,
    fallback: { from, to, reason: "provider_limit", until: at(95) },
    isSaving: false,
    onChoose: fn(),
    runtime: { status: "ready", selection_revision: 1, requested: from, effective: to },
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <Story />
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const KnownTime: Story = {};

export const UnknownTime: Story = {
  args: { fallback: { from, to, reason: "provider_limit" } },
};

export const Saving: Story = { args: { isSaving: true } };

/** The two lines that the conversation keeps: the change and the return. */
export const ConversationMarks: Story = {
  render: () => (
    <div className="flex w-full max-w-3xl flex-col gap-3">
      <LimitChangeMarker view={{ kind: "model-changed", from, to, until: at(95), at: at(0) }} />
      <LimitChangeMarker
        view={{ kind: "model-returned", from: to, to: from, until: at(95), at: at(96) }}
      />
    </div>
  ),
};
