import { useLayoutEffect, useRef, useState } from "react";
import { useVoiceEngine } from "@/systems/session/hooks/use-voice-engine";
import { useVoiceDictation } from "@/systems/session/hooks/use-voice-dictation";
import { useRecordingElapsed } from "@/systems/session/hooks/use-recording-elapsed";
import { useAudioLevel } from "@/systems/session/hooks/use-audio-level";
import type { BrowserAnnotationEditor } from "./use-browser-annotations";

export function useBrowserDictation({ scope, setComment, busy }: BrowserAnnotationEditor) {
  const [notice, setNotice] = useState("");
  const begin = useRef<() => void>(() => undefined);
  const engine = useVoiceEngine(scope.computerId, () => begin.current());
  const dictation = useVoiceDictation({
    transcribe: engine.transcribe,
    maxBytes: engine.maxBytes,
    onText: text =>
      setComment(previous => [previous, text].filter(Boolean).join(" ").slice(0, 8000)),
    onError: setNotice,
    onWarning: setNotice,
    onNotice: setNotice,
    onUntranscribed: setNotice,
  });
  const { start, cancel } = dictation;
  const { allowStart, preload, kind } = engine;
  useLayoutEffect(() => {
    allowStart(!busy);
    begin.current = () => {
      if (busy) return;
      setNotice("");
      if (kind === "local")
        preload(() => {
          cancel();
          return true;
        });
      start();
    };
    return () => {
      allowStart(false);
      begin.current = () => undefined;
    };
  }, [allowStart, busy, cancel, kind, preload, start]);
  const elapsedMs = useRecordingElapsed(dictation.recordedMs, dictation.segmentStartedAt);
  const levels = useAudioLevel(dictation.stream);
  return {
    engine,
    dictation,
    elapsedMs,
    levels,
    notice,
    start: () => {
      if (engine.ready) begin.current();
      else engine.offer();
    },
  };
}
