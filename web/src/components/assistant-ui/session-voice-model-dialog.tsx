import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Progress,
  ProgressLabel,
  ProgressValue,
} from "@compozy/ui";

import type { VoiceEngine } from "@/systems/session/hooks/use-voice-engine";

function megabytes(bytes: number, locale: Locale): string {
  return `${Math.round(bytes / 1_000_000).toLocaleString(locale)} MB`;
}

/** The size is unknown until the daemon answers; zero would read as an empty download. */
function sizeNote(total: number | undefined, locale: Locale): string {
  return total === undefined ? "" : ` (${megabytes(total, locale)})`;
}

function progressText(done: number, total: number | undefined, locale: Locale): string {
  return total === undefined
    ? megabytes(done, locale)
    : m.web_chat_megabytes_of_megabytes_1(
        {
          megabytes: String(megabytes(done, locale)),
          megabytes_1: String(megabytes(total, locale)),
        },
        { locale }
      );
}

function acceptLabel(step: VoiceEngine["step"], total: number | undefined, locale: Locale): string {
  if (step === "failed") return m.web_chat_try_again({}, { locale });
  return total === undefined
    ? m.web_chat_download({}, { locale })
    : m.web_chat_download_megabytes({ megabytes: String(megabytes(total, locale)) }, { locale });
}

function failureText(error: string, locale: Locale): string {
  return m.web_chat_the_speech_model_could_not_be_set_up(
    {
      value: String(error !== "" ? `: ${error}` : "."),
    },
    { locale }
  );
}

export type VoiceModelDialogProps = Pick<
  VoiceEngine,
  "step" | "model" | "error" | "accept" | "close"
>;

/**
 * Asks before the on-device dictation model is downloaded, then shows the download and the load
 * into the browser. Closing it never stops a download: the daemon keeps going in the background.
 */
export function VoiceModelDialog({ step, model, error, accept, close }: VoiceModelDialogProps) {
  const locale = useLocale();

  const total = model?.totalBytes;
  const done = model?.downloadedBytes ?? 0;
  return (
    <Dialog open={step !== "closed"} onOpenChange={open => (open ? undefined : close())}>
      <DialogContent data-testid="composer-voice-model-dialog">
        <DialogHeader>
          <DialogTitle>{m.web_chat_set_up_dictation_on_this_device({}, { locale })}</DialogTitle>
          <DialogDescription>
            {m.web_chat_dictation_runs_whisper_on_this_computers_graphics_card({}, { locale })}
            {sizeNote(total, locale)}
            {m.web_chat_and_checks_every_file_before_keeping_it_your({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        {step === "downloading" ? (
          <Progress
            aria-label={m.web_chat_downloading_the_speech_model({}, { locale })}
            data-testid="composer-voice-model-progress"
            max={total || 1}
            value={done}
          >
            <ProgressLabel>
              {m.web_chat_downloading_the_speech_model_9({}, { locale })}
            </ProgressLabel>
            <ProgressValue>{() => progressText(done, total, locale)}</ProgressValue>
          </Progress>
        ) : null}
        {step === "loading" ? (
          <p className="text-sm text-muted-foreground" role="status">
            {m.web_chat_loading_the_model_into_the_browser_the_first({}, { locale })}
          </p>
        ) : null}
        {step === "failed" ? (
          <p className="text-sm text-destructive" role="alert">
            {failureText(error, locale)}
          </p>
        ) : null}
        <DialogFooter>
          <Button variant="ghost" onClick={close}>
            {step === "downloading" || step === "loading"
              ? m.web_chat_hide({}, { locale })
              : m.web_chat_not_now({}, { locale })}
          </Button>
          {step === "offer" || step === "failed" ? (
            <Button data-testid="composer-voice-model-accept" onClick={accept}>
              {acceptLabel(step, total, locale)}
            </Button>
          ) : null}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
