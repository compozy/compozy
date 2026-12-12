import { PageContent } from "@compozy/ui";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  VOICE_MICROPHONE_OPTIONS,
  VOICE_RECORDING_LIMIT_MS,
  VOICE_SPEECH_LEVELS,
} from "@/systems/session/mocks/voice-fixtures";

import {
  SessionVoiceButtonView,
  type SessionVoiceButtonViewProps,
} from "./session-voice-button-view";

export const meta = definePrototype({
  title: "Composer dictation controls",
  surface: "Composer dictation control",
  route: "/sessions/$id",
  states: [
    { id: "idle", label: "Idle" },
    { id: "recording", label: "Recording" },
    { id: "near-limit", label: "Recording · Near the limit" },
    { id: "paused", label: "Paused" },
    { id: "paused-at-limit", label: "Paused at the limit" },
    { id: "transcribing", label: "Transcribing" },
    { id: "failed", label: "Transcription failed" },
  ],
});

const ignore = () => undefined;

const microphone = {
  name: "Headset Microphone",
  options: VOICE_MICROPHONE_OPTIONS,
  selectedId: "headset",
  onSelect: ignore,
};

type Scenario = Pick<
  SessionVoiceButtonViewProps,
  "phase" | "elapsedMs" | "atLimit" | "failedParts" | "levels"
>;

const scenarios: Record<string, Scenario> = {
  idle: { phase: "idle", elapsedMs: 0 },
  recording: { phase: "recording", elapsedMs: 83_000, levels: VOICE_SPEECH_LEVELS },
  "near-limit": {
    phase: "recording",
    elapsedMs: VOICE_RECORDING_LIMIT_MS - 18_000,
    levels: VOICE_SPEECH_LEVELS,
  },
  paused: { phase: "paused", elapsedMs: 412_000, levels: VOICE_SPEECH_LEVELS },
  "paused-at-limit": {
    phase: "paused",
    elapsedMs: VOICE_RECORDING_LIMIT_MS,
    atLimit: true,
    levels: VOICE_SPEECH_LEVELS,
  },
  transcribing: { phase: "transcribing", elapsedMs: 0 },
  failed: { phase: "failed", elapsedMs: 0, failedParts: 2 },
};

export default function SessionVoiceButtonViewPrototype({ state }: PrototypeProps) {
  const scenario = scenarios[state] ?? scenarios.recording!;
  return (
    <PageContent className="flex max-w-md items-center" density="compact">
      <SessionVoiceButtonView
        {...scenario}
        limitMs={VOICE_RECORDING_LIMIT_MS}
        microphone={microphone}
        onCancel={ignore}
        onKeepTranscribed={ignore}
        onPause={ignore}
        onResume={ignore}
        onRetry={ignore}
        onStart={ignore}
        onStop={ignore}
      />
    </PageContent>
  );
}
