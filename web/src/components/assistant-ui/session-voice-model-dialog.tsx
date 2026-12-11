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

function megabytes(bytes: number): string {
  return `${Math.round(bytes / 1_000_000).toLocaleString()} MB`;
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
  // Unknown until the daemon answers; zero would read as an empty download.
  const total = model?.totalBytes;
  const done = model?.downloadedBytes ?? 0;
  return (
    <Dialog open={step !== "closed"} onOpenChange={open => (open ? undefined : close())}>
      <DialogContent data-testid="composer-voice-model-dialog">
        <DialogHeader>
          <DialogTitle>Set up dictation on this device</DialogTitle>
          <DialogDescription>
            Dictation runs Whisper on this computer&apos;s graphics card. CompozyOS downloads the
            speech model once{total === undefined ? "" : ` (${megabytes(total)})`} and checks every
            file before keeping it. Your voice never leaves this device.
          </DialogDescription>
        </DialogHeader>
        {step === "downloading" ? (
          <Progress
            aria-label="Downloading the speech model"
            data-testid="composer-voice-model-progress"
            max={total || 1}
            value={done}
          >
            <ProgressLabel>Downloading the speech model…</ProgressLabel>
            <ProgressValue>
              {() =>
                total === undefined ? megabytes(done) : `${megabytes(done)} of ${megabytes(total)}`
              }
            </ProgressValue>
          </Progress>
        ) : null}
        {step === "loading" ? (
          <p className="text-sm text-muted-foreground" role="status">
            Loading the model into the browser. The first time takes about a minute.
          </p>
        ) : null}
        {step === "failed" ? (
          <p className="text-sm text-destructive" role="alert">
            The speech model could not be set up{error !== "" ? `: ${error}` : "."}
          </p>
        ) : null}
        <DialogFooter>
          <Button variant="ghost" onClick={close}>
            {step === "downloading" || step === "loading" ? "Hide" : "Not now"}
          </Button>
          {step === "offer" || step === "failed" ? (
            <Button data-testid="composer-voice-model-accept" onClick={accept}>
              {step === "failed"
                ? "Try again"
                : total === undefined
                  ? "Download"
                  : `Download ${megabytes(total)}`}
            </Button>
          ) : null}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
