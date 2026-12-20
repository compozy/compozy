import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";

import type { VoiceLocalModel } from "../adapters/session-voice-api";

function megabytes(bytes: number, locale: Locale = getLocale()): string {
  return m.composer_value_mb(
    { value: Math.round(bytes / 1_000_000).toLocaleString(getLocale()) },
    { locale }
  );
}

export interface SessionVoiceLocalModelRowProps {
  model?: VoiceLocalModel;
  removing: boolean;
  /** Why the last removal failed; the row stays so the operator can try again. */
  removeError?: string;
  onRemove: () => void;
}

/** The on-device model lives on this daemon; removing it frees the disk until the next dictation. */
export function SessionVoiceLocalModelRow({
  model,
  removing,
  removeError,
  onRemove,
}: SessionVoiceLocalModelRowProps) {
  const locale = useLocale();

  if (model === undefined || model.state === "absent") return null;
  const label =
    model.state === "ready"
      ? m.composer_downloaded_value({ value: megabytes(model.totalBytes, locale) }, { locale })
      : model.state === "downloading"
        ? m.composer_downloading_value_of_detail1(
            {
              value: megabytes(model.downloadedBytes, locale),
              detail1: megabytes(model.totalBytes, locale),
            },
            { locale }
          )
        : m.composer_download_failed({}, { locale });
  return (
    <SettingRow
      data-testid="settings-page-general-voice-local-model"
      description={m.composer_whisper_large_v3_turbo_used_for_dictation_when({}, { locale })}
      error={removeError}
      label={m.composer_on_device_model({}, { locale })}
      control={
        <div className="flex items-center gap-3">
          <span className="text-sm text-muted-foreground tabular-nums">{label}</span>
          <Button
            data-testid="settings-page-general-voice-local-model-remove"
            disabled={removing}
            onClick={onRemove}
            size="sm"
            variant="outline"
          >
            {m.composer_remove({}, { locale })}
          </Button>
        </div>
      }
    />
  );
}
