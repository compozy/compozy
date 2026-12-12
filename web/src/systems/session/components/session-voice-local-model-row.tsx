import { Button } from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";

import type { VoiceLocalModel } from "../adapters/session-voice-api";

function megabytes(bytes: number): string {
  return `${Math.round(bytes / 1_000_000).toLocaleString()} MB`;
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
  if (model === undefined || model.state === "absent") return null;
  const label =
    model.state === "ready"
      ? `Downloaded, ${megabytes(model.totalBytes)}`
      : model.state === "downloading"
        ? `Downloading, ${megabytes(model.downloadedBytes)} of ${megabytes(model.totalBytes)}`
        : "Download failed";
  return (
    <SettingRow
      data-testid="settings-page-general-voice-local-model"
      description="Whisper large-v3 turbo, used for dictation when no endpoint is set."
      error={removeError}
      label="On-device model"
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
            Remove
          </Button>
        </div>
      }
    />
  );
}
