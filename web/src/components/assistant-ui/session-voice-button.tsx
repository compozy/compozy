import { useLayoutEffect } from "react";

import { MAX_RECORDING_MS } from "@/systems/session/hooks/use-voice-dictation";
import { useSessionVoiceButton } from "@/systems/session/hooks/use-session-voice-button";

import { SessionVoiceButtonView } from "./session-voice-button-view";
import { VoiceModelDialog } from "./session-voice-model-dialog";

/**
 * Composer dictation. Idle, it renders nothing until the daemon reports a configured
 * `session.voice.endpoint` and the session accepts prompts; a dictation in progress always stays.
 */
export function SessionVoiceButton({ disabled = false }: { disabled?: boolean }) {
  const voice = useSessionVoiceButton();
  const { allowStart } = voice.engine;
  // The hook stays mounted while the prompt gate is closed; a model that finishes loading then
  // must not open the microphone. Layout timing keeps the gate current before any load settles.
  useLayoutEffect(() => allowStart(!disabled), [allowStart, disabled]);
  if (voice.phase === "idle" && (!voice.enabled || disabled)) return null;
  const { step, model, error, accept, close } = voice.engine;
  return (
    // `contents` keeps the layout; the anchor tells this composer's shortcuts from another's.
    <span ref={voice.anchorRef} className="contents">
      <SessionVoiceButtonView
        phase={voice.phase}
        elapsedMs={voice.elapsedMs}
        limitMs={MAX_RECORDING_MS}
        levels={voice.levels}
        atLimit={voice.atLimit}
        disabled={disabled}
        onStart={voice.start}
        onStop={voice.stop}
        onPause={voice.pause}
        onResume={voice.resume}
        onCancel={voice.cancel}
        failedParts={voice.failedParts}
        onRetry={voice.retry}
        onKeepTranscribed={voice.keepTranscribed}
        microphone={{
          name: voice.microphone,
          options: voice.microphones.options,
          selectedId: voice.microphones.selectedId,
          onSelect: voice.microphones.select,
        }}
      />
      <VoiceModelDialog step={step} model={model} error={error} accept={accept} close={close} />
    </span>
  );
}
