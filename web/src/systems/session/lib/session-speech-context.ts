import { createContext } from "react";
import type { SpeechPreferences, SpeechScope } from "./session-speech-types";

export const SpeechContext = createContext<{
  scope: SpeechScope;
  device: { voices: readonly SpeechSynthesisVoice[]; preferences: SpeechPreferences };
} | null>(null);
export const SessionSpeechSourceContext = createContext<{
  sourceSessionId: string;
  inheritedPath: readonly string[];
  inheritedWorkspaceId: string;
} | null>(null);
