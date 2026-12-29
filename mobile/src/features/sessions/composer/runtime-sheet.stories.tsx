import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { ComputerApiError } from "@/data/api-error";
import { fixtureRuntimeOptions } from "@/data/fixture-session-details";
import { SheetFrame } from "@/gallery/screen-frames";

import type { RuntimeDraft } from "./runtime-draft";
import { RuntimeSheet, type RuntimeSheetProps } from "./runtime-sheet";

const noop = () => undefined;

const OPUS: RuntimeDraft = {
  provider: "claude",
  model: "claude-opus-5-6",
  effort: "high",
  fast: false,
};

/** The choices change in the gallery. */
function LiveSheet(initial: RuntimeSheetProps) {
  const [draft, setDraft] = useState(initial.draft);
  return <RuntimeSheet {...initial} draft={draft} onChange={setDraft} />;
}

const meta = {
  title: "Screens/Runtime",
  component: RuntimeSheet,
  args: {
    status: "ready",
    options: fixtureRuntimeOptions,
    current: OPUS,
    draft: OPUS,
    canReset: false,
    saving: false,
    error: null,
    onChange: noop,
    onSave: noop,
    onReset: noop,
    onRetry: noop,
    onCancel: noop,
  },
  parameters: { gallery: "screen" },
  render: args => (
    <SheetFrame>
      <LiveSheet {...args} />
    </SheetFrame>
  ),
} satisfies Meta<typeof RuntimeSheet>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Current: Story = {};

/** The user can change the agent defaults before the first turn. */
export const BeforeFirstMessage: Story = {
  args: { draft: { ...OPUS, effort: "max", fast: true } },
};

/** A selection of this session, with a change that is not saved. */
export const Changed: Story = {
  args: { canReset: true, draft: { ...OPUS, effort: "max", fast: true } },
};

/** Eighteen models with long IDs. The list has a search. */
export const ManyModels: Story = {
  args: {
    draft: {
      provider: "opencode",
      model: "openrouter/grok-5-long-context-thinking-experimental",
      effort: null,
      fast: false,
    },
  },
};

/** This provider selects the model by itself, so there is no model list. */
export const ProviderWithoutModels: Story = {
  args: {
    options: { providers: [{ id: "cursor", name: "Cursor", models: [] }] },
    current: { provider: "cursor", model: null, effort: null, fast: false },
    draft: { provider: "cursor", model: null, effort: null, fast: false },
  },
};

export const NoProviders: Story = {
  args: { options: { providers: [] }, current: null, draft: null },
};

export const Loading: Story = { args: { status: "loading", current: null, draft: null } };

export const LoadFailed: Story = { args: { status: "error", current: null, draft: null } };

/** An older computer refuses the read of the options. */
export const OlderComputer: Story = {
  args: {
    status: "error",
    current: null,
    draft: null,
    error: new ComputerApiError({ status: 403, code: "operation_not_allowed_for_device_kind" }),
  },
};

export const Saving: Story = { args: { draft: { ...OPUS, effort: "max" }, saving: true } };

/** Someone changed the runtime on the computer first. The sheet shows that selection. */
export const ChangedOnComputer: Story = {
  args: {
    canReset: true,
    error: "conflict",
  },
};

export const SaveFailed: Story = {
  args: {
    draft: { ...OPUS, effort: "max" },
    error: "unreachable",
  },
};
