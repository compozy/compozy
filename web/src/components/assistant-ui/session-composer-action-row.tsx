import {
  SessionComposerActionRowView,
  type SessionComposerActionRowProps,
} from "./session-composer-action-row-view";
import { SessionVoiceButton } from "./session-voice-button";

export function SessionComposerActionRow(props: SessionComposerActionRowProps) {
  // Keep dictation mounted when the session stops accepting prompts during a recording.
  return (
    <SessionComposerActionRowView
      {...props}
      voiceControl={<SessionVoiceButton disabled={props.actionState.prompt !== "enabled"} />}
    />
  );
}
