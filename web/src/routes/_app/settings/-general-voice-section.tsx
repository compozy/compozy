import type { Dispatch, SetStateAction } from "react";

import { SessionVoiceLocalModelRow } from "@/systems/session/components/session-voice-local-model-row";
import { useVoiceLocalModelSetting } from "@/systems/session";
import { SettingRow, SettingsGroup, type SettingsGeneralSection } from "@/systems/settings";
import { Input, NativeSelect, NativeSelectOption } from "@compozy/ui";

type GeneralConfig = SettingsGeneralSection["config"];
type VoiceConfig = NonNullable<GeneralConfig["voice"]>;

/** `[session.voice]` defaults, used when the daemon omits the block. */
const DEFAULT_VOICE: VoiceConfig = {
  endpoint: "",
  model: "whisper-1",
  language: "",
  timeout: "2m0s",
  max_bytes: 26_214_400,
};

/**
 * Whisper is multilingual: empty detects the spoken language per recording, which suits anyone
 * who dictates in more than one. A fixed language makes Whisper write other speech in it.
 */
const LANGUAGE_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: "", label: "Detect automatically" },
  { value: "en", label: "English" },
  { value: "pt", label: "Português" },
  { value: "es", label: "Español" },
  { value: "fr", label: "Français" },
  { value: "de", label: "Deutsch" },
  { value: "it", label: "Italiano" },
  { value: "ja", label: "日本語" },
  { value: "zh", label: "中文" },
];

interface VoiceSectionProps {
  draft: GeneralConfig;
  setDraft: Dispatch<SetStateAction<GeneralConfig | null>>;
  disabled?: boolean;
}

/** Composer dictation: where recordings are transcribed. Applies after a restart. */
export function VoiceDictationSection({ draft, setDraft, disabled = false }: VoiceSectionProps) {
  const voice = draft.voice ?? DEFAULT_VOICE;
  const update = (patch: Partial<VoiceConfig>) =>
    setDraft(prev => {
      const current = prev ?? draft;
      return { ...current, voice: { ...(current.voice ?? DEFAULT_VOICE), ...patch } };
    });
  const languages = LANGUAGE_OPTIONS.some(option => option.value === voice.language)
    ? LANGUAGE_OPTIONS
    : [...LANGUAGE_OPTIONS, { value: voice.language, label: voice.language }];

  return (
    <SettingsGroup
      className="@container/voice"
      data-testid="settings-page-general-voice"
      description="Without an endpoint, the composer microphone runs Whisper in this browser after a one-time download you approve. With one, recordings go to a speech-to-text service you run, such as a local whisper.cpp server. No agent or model tokens are used."
      title="Voice dictation"
    >
      <SettingRow
        // A URL needs room: in a narrow pane the field moves under its label and takes the row.
        className="@max-xl/voice:flex-col @max-xl/voice:items-stretch [&>div:last-child]:max-w-full"
        data-testid="settings-page-general-voice-endpoint"
        help="Applies after CompozyOS restarts. Leave empty to transcribe on this device."
        description="OpenAI-compatible /v1/audio/transcriptions URL."
        label="Speech-to-text endpoint"
        control={
          <Input
            className="w-80 max-w-full font-mono @max-xl/voice:w-full"
            data-testid="settings-page-general-voice-endpoint-input"
            disabled={disabled}
            onChange={event => update({ endpoint: event.target.value })}
            placeholder="http://127.0.0.1:8178/v1/audio/transcriptions"
            value={voice.endpoint}
          />
        }
      />
      <SettingRow
        data-testid="settings-page-general-voice-language"
        help="Applies after CompozyOS restarts."
        description="Pick one language only if you always dictate in it; other speech would be written in that language. On this device, automatic uses the browser language."
        label="Dictation language"
        control={
          <NativeSelect
            aria-label="Dictation language"
            data-testid="settings-page-general-voice-language-select"
            disabled={disabled}
            onChange={event => update({ language: event.target.value })}
            value={voice.language}
          >
            {languages.map(option => (
              <NativeSelectOption key={option.value || "auto"} value={option.value}>
                {option.label}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
      <SettingRow
        data-testid="settings-page-general-voice-model"
        help="Applies after CompozyOS restarts."
        description="Sent as the model field. Local servers usually ignore it."
        label="Model"
        control={
          <Input
            className="w-52 font-mono"
            data-testid="settings-page-general-voice-model-input"
            disabled={disabled}
            onChange={event => update({ model: event.target.value })}
            placeholder="whisper-1"
            value={voice.model}
          />
        }
      />
      <LocalModelRow />
    </SettingsGroup>
  );
}

/** Reads the on-device model from the daemon for the settings row. */
function LocalModelRow() {
  const { model, remove, removing, removeError } = useVoiceLocalModelSetting();
  return (
    <SessionVoiceLocalModelRow
      model={model}
      onRemove={remove}
      removeError={removeError}
      removing={removing}
    />
  );
}
