import { PageContent } from "@compozy/ui";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { SettingsGroup } from "@/systems/settings/components/settings-group";

import { VOICE_LOCAL_MODEL_FIXTURES } from "../mocks/voice-fixtures";
import { SessionVoiceLocalModelRow } from "./session-voice-local-model-row";

export const meta = definePrototype({
  title: "On-device dictation model setting",
  surface: "Settings · General · Voice dictation",
  route: "/settings/general",
  states: [
    { id: "absent", label: "Not downloaded (row hidden)" },
    { id: "downloading", label: "Downloading" },
    { id: "ready", label: "Downloaded" },
    { id: "failed", label: "Download failed" },
    { id: "remove-failed", label: "Removal failed" },
  ],
});

const ignore = () => undefined;

export default function SessionVoiceLocalModelRowPrototype({ state }: PrototypeProps) {
  const removeFailed = state === "remove-failed";
  const model =
    state === "absent" || state === "downloading" || state === "failed"
      ? VOICE_LOCAL_MODEL_FIXTURES[state]
      : VOICE_LOCAL_MODEL_FIXTURES.ready;
  return (
    <PageContent density="compact">
      <SettingsGroup title="Voice dictation">
        <SessionVoiceLocalModelRow
          model={model}
          onRemove={ignore}
          removeError={removeFailed ? "Couldn't remove the dictation model: 500" : undefined}
          removing={false}
        />
      </SettingsGroup>
    </PageContent>
  );
}
