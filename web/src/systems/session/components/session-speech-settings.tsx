import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption } from "@compozy/ui";
import { useMemo } from "react";

import { SettingRow, SettingsGroup } from "@/systems/settings";
import { useSessionSpeechDevice } from "../hooks/use-session-speech-device";
import { selectLocalSpeechVoice } from "../lib/session-speech-native";
import { saveSpeechPreferences, SPEECH_RATES } from "../lib/session-speech-preferences";

export function SessionSpeechSettings() {
  const locale = useLocale();
  const numberFormat = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const { voices, preferences } = useSessionSpeechDevice();
  const language = preferences.language || locale;
  const languages = [...new Set(voices.map(voice => voice.lang))].sort();
  if (preferences.language && !languages.includes(preferences.language))
    languages.push(preferences.language);
  const matching = voices.filter(
    voice => voice.lang.toLowerCase().split("-")[0] === language.toLowerCase().split("-")[0]
  );
  const selected = matching.some(voice => voice.voiceURI === preferences.voiceURI)
    ? (preferences.voiceURI ?? "")
    : "";
  const available = selectLocalSpeechVoice(voices, preferences, locale) !== null;
  const languageLabel = m.web_chat_speech_language({}, { locale });
  const voiceLabel = m.web_chat_speech_voice({}, { locale });
  const rateLabel = m.web_chat_speech_speed({}, { locale });
  const automatic = m.web_chat_speech_automatic({}, { locale });
  return (
    <SettingsGroup
      title={m.web_chat_speech_read_aloud({}, { locale })}
      description={m.web_chat_speech_device_only({}, { locale })}
    >
      {!available ? (
        <p role="status" className="text-small-body text-muted-foreground">
          {m.web_chat_speech_unavailable({}, { locale })}
        </p>
      ) : null}
      <SettingRow
        label={languageLabel}
        control={
          <NativeSelect
            aria-label={languageLabel}
            value={preferences.language ?? ""}
            onChange={event =>
              saveSpeechPreferences({ language: event.target.value || null, voiceURI: null })
            }
          >
            <NativeSelectOption value="">{automatic}</NativeSelectOption>
            {languages.map(lang => (
              <NativeSelectOption key={lang} value={lang}>
                {lang}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
      <SettingRow
        label={voiceLabel}
        control={
          <NativeSelect
            aria-label={voiceLabel}
            value={selected}
            onChange={event => saveSpeechPreferences({ voiceURI: event.target.value || null })}
          >
            <NativeSelectOption value="">{automatic}</NativeSelectOption>
            {matching.map(voice => (
              <NativeSelectOption key={voice.voiceURI} value={voice.voiceURI}>
                {voice.name}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
      <SettingRow
        label={rateLabel}
        control={
          <NativeSelect
            aria-label={rateLabel}
            value={String(preferences.rate)}
            onChange={event => saveSpeechPreferences({ rate: Number(event.target.value) })}
          >
            {SPEECH_RATES.map(rate => (
              <NativeSelectOption key={rate} value={String(rate)}>
                {numberFormat.format(rate)}×
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
    </SettingsGroup>
  );
}
