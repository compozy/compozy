import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import {
  downloadVoiceLocalModel,
  transcribeVoiceRecording,
  type VoiceLocalModel,
} from "../adapters/session-voice-api";
import {
  voiceLocalModelOptions,
  voiceLocalSupportOptions,
  voiceStatusOptions,
} from "../lib/session-voice-query-options";
import { prepareLocalEngine, transcribeLocally, whisperLanguage } from "../lib/voice-local-engine";

export type VoiceEngineKind = "server" | "local" | "none";

/** Where the on-device model stands, from the operator's first click to a loaded engine. */
export type LocalModelStep = "closed" | "offer" | "downloading" | "loading" | "failed";

export interface VoiceEngine {
  kind: VoiceEngineKind;
  maxBytes: number;
  transcribe: (recording: Blob, signal: AbortSignal) => Promise<string>;
  /** True when dictation can start now; false means the model has to be set up first. */
  ready: boolean;
  model?: VoiceLocalModel;
  step: LocalModelStep;
  error: string;
  /** Opens the setup dialog for the on-device model. */
  offer: () => void;
  /** Downloads the model the operator agreed to, then loads it into the browser. */
  accept: () => void;
  close: () => void;
  /**
   * Loads a downloaded model ahead of the first part. When it cannot load, `onFailed` stops the
   * dictation that needs it and the dialog shows why; it returns false if none needs it anymore.
   */
  preload: (onFailed: () => boolean) => void;
  /**
   * Whether the composer accepts prompts now. A model that finishes loading while it does not
   * leaves dictation idle instead of opening the microphone.
   */
  allowStart: (allowed: boolean) => void;
}

/**
 * Picks how dictation turns speech into text: the endpoint configured in `session.voice` when there
 * is one, otherwise Whisper on this device's GPU, downloaded once with the operator's consent.
 * `onLoaded` runs when the model finishes loading after that consent, so dictation starts at once.
 */
export function useVoiceEngine(
  computerId: ComputerId | undefined,
  onLoaded: () => void
): VoiceEngine {
  const queryClient = useQueryClient();
  const status = useQuery(voiceStatusOptions(computerId));
  const server = status.data?.enabled === true;
  const support = useQuery({ ...voiceLocalSupportOptions(), enabled: status.isSuccess && !server });
  const kind: VoiceEngineKind = server ? "server" : support.data === true ? "local" : "none";
  const [step, setStep] = useState<LocalModelStep>("closed");
  const [error, setError] = useState("");
  const model = useQuery({
    ...voiceLocalModelOptions(step === "downloading"),
    enabled: kind === "local",
  });
  const language = whisperLanguage(status.data?.language ?? "", navigator.language);

  /** A dialog closed while loading means the operator moved on: dictation must not start by itself. */
  const waitingRef = useRef(false);
  const startAllowedRef = useRef(true);
  /**
   * Each accept starts an attempt and each close dismisses it. A load or download request that
   * settles after its attempt was dismissed must not reopen the dialog the operator hid.
   */
  const attemptRef = useRef(0);
  // Leaving the composer while the model loads must not start a recording nobody can see.
  useEffect(
    () => () => {
      waitingRef.current = false;
    },
    []
  );
  const loadEngine = useCallback(() => {
    const attempt = attemptRef.current;
    waitingRef.current = true;
    prepareLocalEngine().then(
      () => {
        if (attempt === attemptRef.current) setStep("closed");
        if (waitingRef.current && startAllowedRef.current) onLoaded();
        waitingRef.current = false;
      },
      (cause: unknown) => {
        if (attempt !== attemptRef.current) return;
        setError(cause instanceof Error ? cause.message : String(cause));
        setStep("failed");
      }
    );
  }, [onLoaded]);

  const state = model.data?.state;
  // The download ends on the daemon; loading the engine is the browser's side of it.
  const downloaded = step === "downloading" && state === "ready";
  useEffect(() => {
    if (downloaded) loadEngine();
  }, [downloaded, loadEngine]);
  const downloadFailed = step === "downloading" && state === "failed";
  const shownStep: LocalModelStep = downloaded ? "loading" : downloadFailed ? "failed" : step;
  const shownError = downloadFailed ? (model.data?.error ?? "") : error;

  const accept = useCallback(() => {
    attemptRef.current += 1;
    const attempt = attemptRef.current;
    setError("");
    if (state === "ready") {
      setStep("loading");
      loadEngine();
      return;
    }
    setStep("downloading");
    downloadVoiceLocalModel().then(
      // The download runs on the daemon whether or not the dialog is still open.
      next => queryClient.setQueryData(voiceLocalModelOptions(true).queryKey, next),
      (cause: unknown) => {
        if (attempt !== attemptRef.current) return;
        setError(cause instanceof Error ? cause.message : String(cause));
        setStep("failed");
      }
    );
  }, [loadEngine, queryClient, state]);

  const preload = useCallback((onFailed: () => boolean) => {
    prepareLocalEngine().catch((cause: unknown) => {
      if (!onFailed()) return;
      setError(cause instanceof Error ? cause.message : String(cause));
      setStep("failed");
    });
  }, []);

  const transcribe = useMemo(
    () =>
      kind === "local"
        ? (recording: Blob, signal: AbortSignal) => transcribeLocally(recording, language, signal)
        : (recording: Blob, signal: AbortSignal) =>
            transcribeVoiceRecording(recording, signal, computerId),
    [computerId, kind, language]
  );

  return {
    kind,
    maxBytes: status.data?.maxBytes ?? 0,
    transcribe,
    ready: kind === "server" || (kind === "local" && state === "ready"),
    model: model.data,
    step: shownStep,
    error: shownError,
    offer: useCallback(() => setStep("offer"), []),
    accept,
    close: useCallback(() => {
      attemptRef.current += 1;
      waitingRef.current = false;
      setStep("closed");
    }, []),
    preload,
    allowStart: useCallback((allowed: boolean) => {
      startAllowedRef.current = allowed;
    }, []),
  };
}
