import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { SessionSpeechControlsView } from "./session-speech-controls-view";
import type { SpeechPhase } from "../lib/session-speech-types";

export const meta = definePrototype({
  title: "Assistant read aloud",
  surface: "Session playback controls",
  route: "/sessions/$id",
  states: [
    { id: "loading", label: "Starting" },
    { id: "playing", label: "Playing" },
    { id: "paused", label: "Paused" },
    { id: "ended", label: "Finished" },
    { id: "error", label: "Unavailable" },
  ],
});
const ignore = () => undefined;
export default function SessionSpeechControlsPrototype({ state }: PrototypeProps) {
  return (
    <PageContent className="flex max-w-md items-center" density="compact">
      <SessionSpeechControlsView
        phase={state as SpeechPhase}
        failure="unavailable"
        onPause={ignore}
        onResume={ignore}
        onStop={ignore}
        onReplay={ignore}
      />
    </PageContent>
  );
}
