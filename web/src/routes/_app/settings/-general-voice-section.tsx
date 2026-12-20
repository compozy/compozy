import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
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
const LANGUAGE_OPTIONS = (locale: Locale): ReadonlyArray<{ value: string; label: string }> => [
  {
    value: "",
    get label() {
      return m.web_routes_detect_automatically({}, { locale });
    },
  },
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
  const locale = useLocale();

  const voice = draft.voice ?? DEFAULT_VOICE;
  const update = (patch: Partial<VoiceConfig>) =>
    setDraft(prev => {
      const current = prev ?? draft;
      return { ...current, voice: { ...(current.voice ?? DEFAULT_VOICE), ...patch } };
    });
  const languages = LANGUAGE_OPTIONS(locale).some(option => option.value === voice.language)
    ? LANGUAGE_OPTIONS(locale)
    : [...LANGUAGE_OPTIONS(locale), { value: voice.language, label: voice.language }];

  return (
    <SettingsGroup
      className="@container/voice"
      data-testid="settings-page-general-voice"
      description={m.web_routes_without_an_endpoint_the_composer_microphone_runs_whisper(
        {},
        { locale }
      )}
      title={m.web_routes_voice_dictation({}, { locale })}
    >
      <SettingRow
        // A URL needs room: in a narrow pane the field moves under its label and takes the row.
        className="@max-xl/voice:flex-col @max-xl/voice:items-stretch [&>div:last-child]:max-w-full"
        data-testid="settings-page-general-voice-endpoint"
        help={m.web_routes_applies_after_compozyos_restarts_leave_empty_to_transcribe(
          {},
          { locale }
        )}
        description={m.web_routes_openai_compatible_v1_audio_transcriptions_url({}, { locale })}
        label={m.web_routes_speech_to_text_endpoint({}, { locale })}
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
        help={m.web_routes_applies_after_compozyos_restarts({}, { locale })}
        description={m.web_routes_pick_one_language_only_if_you_always_dictate({}, { locale })}
        label={m.web_routes_dictation_language({}, { locale })}
        control={
          <NativeSelect
            aria-label={m.web_routes_dictation_language({}, { locale })}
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
        help={m.web_routes_applies_after_compozyos_restarts({}, { locale })}
        description={m.web_routes_sent_as_the_model_field_local_servers_usually({}, { locale })}
        label={m.web_routes_model({}, { locale })}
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
