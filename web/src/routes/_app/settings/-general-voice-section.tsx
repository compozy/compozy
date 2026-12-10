import type { Dispatch, SetStateAction } from "react";

import { SettingRow, SettingsGroup, type SettingsGeneralSection } from "@/systems/settings";
import { Input, NativeSelect, NativeSelectOption, Switch } from "@compozy/ui";

type GeneralConfig = SettingsGeneralSection["config"];
type VoiceConfig = NonNullable<GeneralConfig["voice"]>;

/** `[session.voice]` defaults, used when the daemon omits the block. */
const DEFAULT_VOICE: VoiceConfig = {
  endpoint: "",
  model: "whisper-1",
  language: "",
  timeout: "2m0s",
  max_bytes: 26_214_400,
  live: true,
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
      data-testid="settings-page-general-voice"
      description="The microphone in the composer sends recordings to a speech-to-text service you run, such as a local whisper.cpp server. No agent or model tokens are used."
      title="Voice dictation"
    >
      <SettingRow
        data-testid="settings-page-general-voice-endpoint"
        help="Applies after CompozyOS restarts. Leave empty to hide the microphone."
        description="OpenAI-compatible /v1/audio/transcriptions URL."
        label="Speech-to-text endpoint"
        control={
          <Input
            className="w-80 font-mono"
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
        description="Pick one language only if you always dictate in it; other speech would be written in that language."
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
        data-testid="settings-page-general-voice-live"
        help="Applies after CompozyOS restarts."
        description="Re-sends the part being recorded every few seconds while you speak. Each re-send is a full transcription, so turn this off for a service that bills per request."
        label="Show text while you speak"
        control={
          <Switch
            aria-label="Show text while you speak"
            checked={voice.live !== false}
            data-testid="settings-page-general-voice-live-switch"
            disabled={disabled}
            onCheckedChange={checked => update({ live: checked === true })}
          />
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
    </SettingsGroup>
  );
}
