import { daemonFetch } from "@/lib/api-client";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";

/** Served by the daemon after it verified each file against the digest pinned in its manifest. */
const MODEL_FILES_PATH = "/api/voice/local-model/files/";
const RUNTIME_FILE = "runtime/ort-wasm-simd-threaded.asyncify";
/** Whisper hears 16 kHz mono; the browser resamples the recording to it. */
const SAMPLE_RATE = 16_000;

type Transcribe = (
  audio: Float32Array,
  options: { language?: string; task: "transcribe" }
) => Promise<{ text: string } | { text: string }[]>;

let enginePromise: Promise<Transcribe> | null = null;

/**
 * The on-device engine runs Whisper on the GPU through WebGPU, with 16-bit float shaders. The
 * hosted page is left out: its requests need a per-request proof the model loader cannot sign.
 */
export async function localEngineSupported(): Promise<boolean> {
  if (typeof window === "undefined" || !window.isSecureContext || isHostedBrowserMode()) {
    return false;
  }
  const gpu = (navigator as Navigator & { gpu?: { requestAdapter: () => Promise<unknown> } }).gpu;
  if (gpu === undefined) return false;
  try {
    const adapter = (await gpu.requestAdapter()) as { features?: Set<string> } | null;
    return adapter?.features?.has("shader-f16") === true;
  } catch {
    return false;
  }
}

async function loadEngine(): Promise<Transcribe> {
  const { env, pipeline } = await import("@huggingface/transformers");
  const base = `${window.location.origin}${MODEL_FILES_PATH}`;
  // Every byte comes from the daemon: never the Hugging Face Hub, never a CDN.
  env.allowLocalModels = false;
  env.allowRemoteModels = true;
  env.remoteHost = base;
  env.remotePathTemplate = "{model}/";
  env.fetch = daemonFetch;
  // The cached runtime would be imported from a blob: URL, which the page policy refuses.
  env.useWasmCache = false;
  const wasm = env.backends.onnx.wasm;
  if (wasm !== undefined) {
    wasm.wasmPaths = { mjs: `${base}${RUNTIME_FILE}.mjs`, wasm: `${base}${RUNTIME_FILE}.wasm` };
  }
  const recognizer = await pipeline("automatic-speech-recognition", "model", {
    device: "webgpu",
    dtype: { encoder_model: "q4f16", decoder_model_merged: "q4f16" },
  });
  return recognizer as unknown as Transcribe;
}

/** Loads the model into the browser once per page; a failed load is retried on the next call. */
export function prepareLocalEngine(): Promise<Transcribe> {
  enginePromise ??= loadEngine().catch((error: unknown) => {
    enginePromise = null;
    throw error;
  });
  return enginePromise;
}

async function decodeRecording(recording: Blob): Promise<Float32Array> {
  const context = new AudioContext({ sampleRate: SAMPLE_RATE });
  try {
    const audio = await context.decodeAudioData(await recording.arrayBuffer());
    if (audio.numberOfChannels === 1) return audio.getChannelData(0);
    const mono = new Float32Array(audio.length);
    for (let channel = 0; channel < audio.numberOfChannels; channel += 1) {
      const data = audio.getChannelData(channel);
      for (let i = 0; i < data.length; i += 1) mono[i] += data[i] / audio.numberOfChannels;
    }
    return mono;
  } finally {
    void context.close();
  }
}

/** Whisper takes a bare language code; the browser's `pt-BR` becomes `pt`. */
export function whisperLanguage(configured: string, browser: string): string {
  const pick = configured.trim() !== "" ? configured : browser;
  return pick.trim().toLowerCase().split(/[-_]/)[0] ?? "";
}

/** Transcribes one part on this device; the audio never leaves the browser. */
export async function transcribeLocally(
  recording: Blob,
  language: string,
  signal: AbortSignal
): Promise<string> {
  const engine = await prepareLocalEngine();
  signal.throwIfAborted();
  const audio = await decodeRecording(recording);
  signal.throwIfAborted();
  let output: Awaited<ReturnType<Transcribe>>;
  try {
    output = await engine(audio, { ...(language !== "" ? { language } : {}), task: "transcribe" });
  } catch (error) {
    // A browser language Whisper does not know falls back to detection rather than failing.
    if (language === "" || !String(error).toLowerCase().includes("language")) throw error;
    output = await engine(audio, { task: "transcribe" });
  }
  signal.throwIfAborted();
  const text = Array.isArray(output) ? output.map(item => item.text).join(" ") : output.text;
  return text.split(/\s+/).filter(Boolean).join(" ");
}
