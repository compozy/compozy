import { useEffect, useState } from "react";

import { frameLevel } from "../lib/voice-dictation-parts";

/** Bars drawn by the recording meter; the newest level enters on the right. */
export const AUDIO_LEVEL_BARS = 24;

const SAMPLE_MS = 80;

const SILENT_LEVELS: readonly number[] = Array.from({ length: AUDIO_LEVEL_BARS }, () => 0);

interface Meter {
  context: AudioContext;
  source: MediaStreamAudioSourceNode;
  analyser: AnalyserNode;
}

/**
 * The meter is decoration: a browser that refuses the audio graph leaves it flat, and the
 * recording, which does not depend on it, goes on.
 */
function openMeter(stream: MediaStream): Meter | null {
  let context: AudioContext | undefined;
  try {
    context = new AudioContext();
    const source = context.createMediaStreamSource(stream);
    const analyser = context.createAnalyser();
    analyser.fftSize = 512;
    source.connect(analyser);
    return { context, source, analyser };
  } catch {
    void context?.close().catch(() => undefined);
    return null;
  }
}

/**
 * Microphone loudness over the last couple of seconds, for the recording meter. Reads the live
 * stream through an AnalyserNode in this browser only; nothing is sent anywhere.
 */
export function useAudioLevel(stream: MediaStream | null): readonly number[] {
  const [levels, setLevels] = useState<readonly number[]>(SILENT_LEVELS);
  useEffect(() => {
    if (stream === null || typeof AudioContext === "undefined") return;
    const meter = openMeter(stream);
    if (meter === null) return;
    const { context, source, analyser } = meter;
    const frame = new Uint8Array(analyser.fftSize);
    const timer = window.setInterval(() => {
      analyser.getByteTimeDomainData(frame);
      const level = frameLevel(frame);
      setLevels(previous => [...previous.slice(1), level]);
    }, SAMPLE_MS);
    return () => {
      window.clearInterval(timer);
      source.disconnect();
      void context.close();
    };
  }, [stream]);
  return stream === null ? SILENT_LEVELS : levels;
}
