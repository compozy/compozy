import type { Meta, StoryObj } from "@storybook/react-vite";

import { CircleCheck, CircleDashed } from "../../../../icons";
import { TokenFlow, type TokenFlowEntry } from "../token-flow";

const M = 1_000_000;
const ENTRIES: readonly TokenFlowEntry[] = [
  {
    id: "lead",
    label: "Lead",
    source: "lead",
    outcome: "open",
    uses: [{ model: "opus", tokens: 13.8 * M }],
  },
  {
    id: "synara",
    label: "r1-synara",
    source: "research",
    outcome: "finished",
    uses: [
      { model: "opus", tokens: 27 * M },
      { model: "astra", tokens: 21 * M },
    ],
  },
  {
    id: "stream",
    label: "s1-stream",
    source: "build",
    outcome: "open",
    uses: [{ model: "astra", tokens: 81 * M }],
  },
  {
    id: "native",
    label: "s2-native",
    source: "build",
    outcome: "finished",
    uses: [
      { model: "opus", tokens: 39 * M },
      { model: null, tokens: 6 * M },
    ],
  },
  {
    id: "fable",
    label: "review-fable",
    source: "review",
    outcome: "open",
    uses: [{ model: "fable", tokens: 18.8 * M }],
  },
];

const meta: Meta<typeof TokenFlow> = {
  title: "components/custom/run-charts/TokenFlow",
  component: TokenFlow,
  parameters: { layout: "padded" },
  args: {
    title: "Where the tokens went",
    sources: [
      { id: "lead", label: "Lead", color: "brand" },
      { id: "research", label: "Research", color: "group-1" },
      { id: "build", label: "Build", color: "group-2" },
      { id: "review", label: "Review", color: "group-3" },
    ],
    models: [
      { id: "opus", label: "Opus 5.6 High", color: "brand" },
      { id: "astra", label: "GPT-6.3 Astra High", color: "group-8" },
      { id: "fable", label: "Fable 5.2 High", color: "group-6" },
    ],
    outcomes: [
      { id: "finished", label: "Finished work", color: "success", mark: <CircleCheck /> },
      { id: "open", label: "In progress", color: "neutral", mark: <CircleDashed /> },
    ],
    entries: ENTRIES,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Finished: Story = {};

export const Live: Story = { args: { live: true } };

export const NotComplete: Story = {
  args: {
    entries: [
      ...ENTRIES,
      { id: "home", label: "s6-home", source: "build", outcome: "open", uses: null },
      { id: "final", label: "final-check", source: "review", outcome: "open", uses: null },
    ],
  },
};

export const Narrow: Story = {
  decorators: [
    Story => (
      <div className="w-80">
        <Story />
      </div>
    ),
  ],
};

export const Empty: Story = { args: { entries: [] } };
