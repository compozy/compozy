import type { Meta, StoryObj } from "@storybook/react-native";

import { LockScreenPreview, type PreviewNotification } from "./notification-preview";

const permission: PreviewNotification = {
  title: "Studio MacBook Pro · Fix flaky checkout test",
  body: "Wants to run: go test ./internal/checkout -run TestRetry",
  time: "now",
  channel: "Needs you",
};

const question: PreviewNotification = {
  title: "Home iMac · Plan the billing migration",
  body: "Which database should the first step move?",
  time: "4m ago",
  channel: "Needs you",
};

const meta = {
  title: "Screens/Notifications",
  component: LockScreenPreview,
  args: { notifications: [permission] },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof LockScreenPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Permission: Story = {};

/** One notification for each computer and session (Business Rule 29). */
export const TwoSessions: Story = { args: { notifications: [permission, question] } };

/** US-020.EC-2: a second request of the same session replaces the text, with no sound. */
export const ReplacedInPlace: Story = {
  args: {
    notifications: [{ ...permission, body: "Wants to edit: internal/checkout/retry.go" }, question],
  },
};

/** US-023.AC-1: the first request was answered on a computer, so only the other session stays. */
export const AnsweredElsewhere: Story = { args: { notifications: [question] } };

export const Finished: Story = {
  args: { notifications: [{ ...permission, body: "Finished a turn", channel: "Finished" }] },
};

/** The title and the text that the agent wrote. */
export const AgentNotice: Story = {
  args: {
    notifications: [
      {
        title: "Studio MacBook Pro · The release is ready",
        body: "All checks passed on the release branch. I can publish it when you are back.",
        time: "now",
        channel: "Agent notices",
      },
    ],
  },
};

/** The phone could not read the encrypted text of a notice. */
export const AgentNoticeFallback: Story = {
  args: {
    notifications: [
      {
        title: "An agent on Studio MacBook Pro sent a notice",
        time: "now",
        channel: "Agent notices",
      },
    ],
  },
};

/** US-022.AC-2: the phone could not read the encrypted text. */
export const FallbackNamed: Story = {
  args: {
    notifications: [{ title: "Studio MacBook Pro needs you", time: "now", channel: "Needs you" }],
  },
};

/** US-022.EC-1: the computer sends no text and no computer name. */
export const FallbackAnonymous: Story = {
  args: {
    notifications: [{ title: "CompozyOS: a session needs you", time: "now", channel: "Needs you" }],
  },
};

/** `compozy remote push test` (US-024.AC-4). */
export const TestNotification: Story = {
  args: {
    notifications: [
      { title: "Studio MacBook Pro · Test notification", time: "now", channel: "Needs you" },
    ],
  },
};
