import { fixtureCommands } from "@/data/fixture-sessions";

import type { ComposerProps } from "./composer";
import { sendModeChoices } from "./send-feedback";

const noop = () => undefined;

/** The composer of the stories, with everything that a session of a computer gives it. */
export const STORY_COMPOSER: ComposerProps = {
  text: "",
  images: [],
  canSend: false,
  turnRunning: false,
  commands: fixtureCommands,
  runtime: { provider: "claude", model: "claude-opus-5-6", reasoning_effort: "high" },
  contextPercent: 38,
  onChangeText: noop,
  onPickCommand: noop,
  onOpenRuntime: noop,
  onQueueAction: noop,
  onCancelEdit: noop,
  onRemoveQuote: noop,
  onAttach: noop,
  onRemoveImage: noop,
  onRetryImage: noop,
  onSend: noop,
  onStop: noop,
};

/** What a running turn adds to the composer. */
export const STORY_TURN = {
  turnRunning: true,
  canSteer: true,
  workingSince: new Date(Date.now() - 63_000).toISOString(),
  sendChoices: sendModeChoices({ stopping: false, queueFull: false }),
} satisfies Partial<ComposerProps>;
