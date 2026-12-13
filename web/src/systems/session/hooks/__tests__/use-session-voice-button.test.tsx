// Suite: composer dictation on the on-device engine
// Invariant: a dictation stays on the engine it started on, so audio recorded for this device never
// reaches the daemon, and a model that cannot load pauses the recording and says why at once.
// Boundary IN: useSessionVoiceButton with the real dictation, engine and voice adapter.
// Boundary OUT: the network seam (fetch), the recorder, the composer store and the browser engine.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { voiceStatusOptions } from "../../lib/session-voice-query-options";
import { useSessionVoiceButton } from "../use-session-voice-button";

const engine = vi.hoisted(() => ({
  prepare: vi.fn(async (): Promise<unknown> => undefined),
  transcribe: vi.fn(async () => "texto local"),
}));
const composer = vi.hoisted(() => ({ text: "" }));

vi.mock("../../lib/voice-local-engine", async importOriginal => ({
  ...(await importOriginal<typeof import("../../lib/voice-local-engine")>()),
  localEngineSupported: async () => true,
  prepareLocalEngine: engine.prepare,
  transcribeLocally: engine.transcribe,
}));

vi.mock("@assistant-ui/react", async importOriginal => {
  const aui = {
    composer: {
      getState: () => ({ text: composer.text }),
      setText: (text: string) => {
        composer.text = text;
      },
    },
  };
  return {
    ...(await importOriginal<typeof import("@assistant-ui/react")>()),
    useAui: () => aui,
  };
});

class FakeRecorder {
  static isTypeSupported = () => true;
  state: "inactive" | "recording" | "paused" = "inactive";
  mimeType = "audio/webm";
  ondataavailable: ((event: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  start() {
    this.state = "recording";
  }
  pause() {
    this.state = "paused";
  }
  resume() {
    this.state = "recording";
  }
  stop() {
    this.state = "inactive";
    this.ondataavailable?.({ data: new Blob(["opus"], { type: this.mimeType }) });
    this.onstop?.();
  }
}

describe("useSessionVoiceButton on this device", () => {
  let endpoint = false;
  let uploads = 0;
  let now = 0;

  beforeEach(() => {
    endpoint = false;
    uploads = 0;
    now = 0;
    composer.text = "Por favor,";
    engine.prepare.mockReset().mockResolvedValue(undefined);
    engine.transcribe.mockClear();
    vi.spyOn(performance, "now").mockImplementation(() => now);
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("MediaRecorder", FakeRecorder);
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: {
        getUserMedia: async () => ({
          getTracks: () => [{ label: "Laptop Microphone", stop: vi.fn(), onended: null }],
        }),
        enumerateDevices: async () => [],
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      },
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const request = input instanceof Request ? input : new Request(String(input), init);
        const { pathname } = new URL(request.url, "http://localhost");
        if (pathname === "/api/voice") {
          return Response.json({ enabled: endpoint, max_bytes: 1 << 20, language: "pt" });
        }
        if (pathname === "/api/voice/local-model") {
          return Response.json({ state: "ready", downloaded_bytes: 1, total_bytes: 1 });
        }
        if (pathname === "/api/voice/transcriptions") {
          uploads += 1;
          return Response.json({ text: "texto do servidor" });
        }
        return Response.json({ error: "unexpected" }, { status: 404 });
      })
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  async function renderReady() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(() => useSessionVoiceButton(), { wrapper });
    await waitFor(() => expect(result.current.engine.ready).toBe(true));
    return { client, result };
  }

  it("Should keep a dictation on this device when an endpoint is configured meanwhile", async () => {
    const { client, result } = await renderReady();
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe("recording"));

    endpoint = true;
    await act(() => client.invalidateQueries({ queryKey: voiceStatusOptions(undefined).queryKey }));
    await waitFor(() => expect(result.current.engine.kind).toBe("server"));
    now += 3_000;
    act(() => result.current.stop());

    await waitFor(() => expect(composer.text).toBe("Por favor, texto local"));
    expect(uploads).toBe(0);

    // The next dictation starts on the endpoint.
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe("recording"));
    now += 3_000;
    act(() => result.current.stop());
    await waitFor(() => expect(uploads).toBe(1));
  });

  it("Should pause and show why when the model cannot load, and go on after a retry", async () => {
    let refuse: (cause: Error) => void = () => undefined;
    engine.prepare.mockReturnValueOnce(
      new Promise((_resolve, reject) => {
        refuse = reject;
      })
    );
    const { result } = await renderReady();
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe("recording"));
    now += 3_000;
    await act(async () => refuse(new Error("GPU out of memory")));

    expect(result.current.phase).toBe("paused");
    expect(result.current.engine.step).toBe("failed");
    expect(result.current.engine.error).toBe("GPU out of memory");

    // Resuming by hand tries the model again instead of recording on without it.
    act(() => result.current.engine.close());
    engine.prepare.mockRejectedValueOnce(new Error("still no memory"));
    await act(async () => result.current.resume());
    expect(result.current.phase).toBe("paused");
    expect(result.current.engine.error).toBe("still no memory");

    await act(async () => result.current.engine.accept());
    await waitFor(() => expect(result.current.phase).toBe("recording"));
    expect(result.current.engine.step).toBe("closed");
    act(() => result.current.stop());
    await waitFor(() => expect(composer.text).toBe("Por favor, texto local"));
  });

  it("Should not open the microphone when the model fails before recording starts", async () => {
    const stop = vi.fn();
    let grant: (media: unknown) => void = () => undefined;
    navigator.mediaDevices.getUserMedia = () =>
      new Promise(resolve => {
        grant = media => resolve(media as MediaStream);
      });
    engine.prepare.mockRejectedValueOnce(new Error("no adapter"));
    const { result } = await renderReady();
    await act(async () => result.current.start());
    expect(result.current.phase).toBe("idle");
    expect(result.current.engine.step).toBe("failed");
    await act(async () => grant({ getTracks: () => [{ label: "", stop }] }));
    expect(stop).toHaveBeenCalled();
    expect(result.current.phase).toBe("idle");
  });

  it("Should keep the recording when the model fails as the microphone opens", async () => {
    let refuse: (cause: Error) => void = () => undefined;
    let grant: (media: unknown) => void = () => undefined;
    engine.prepare.mockReturnValueOnce(
      new Promise((_resolve, reject) => {
        refuse = reject;
      })
    );
    navigator.mediaDevices.getUserMedia = () =>
      new Promise(resolve => {
        grant = media => resolve(media as MediaStream);
      });
    let markRecording: () => void = () => undefined;
    const recording = new Promise<void>(resolve => {
      markRecording = resolve;
    });
    vi.spyOn(FakeRecorder.prototype, "start").mockImplementation(function (this: FakeRecorder) {
      this.state = "recording";
      markRecording();
    });
    const { result } = await renderReady();
    act(() => result.current.start());
    // One batch: the recorder is running, but React has not rendered the recording phase yet.
    await act(async () => {
      grant({ getTracks: () => [{ label: "", stop: vi.fn(), onended: null }] });
      await recording;
      expect(result.current.phase).toBe("requesting");
      refuse(new Error("GPU out of memory"));
    });
    expect(result.current.phase).toBe("paused");
    expect(result.current.engine.step).toBe("failed");
  });

  it("Should leave a later endpoint dictation alone when an older load fails", async () => {
    let refuse: (cause: Error) => void = () => undefined;
    engine.prepare.mockReturnValueOnce(
      new Promise((_resolve, reject) => {
        refuse = reject;
      })
    );
    const { client, result } = await renderReady();
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe("recording"));
    act(() => result.current.cancel());
    endpoint = true;
    await act(() => client.invalidateQueries({ queryKey: voiceStatusOptions(undefined).queryKey }));
    await waitFor(() => expect(result.current.engine.kind).toBe("server"));
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe("recording"));

    await act(async () => refuse(new Error("GPU out of memory")));
    expect(result.current.phase).toBe("recording");
    expect(result.current.engine.step).toBe("closed");
  });

  it("Should say nothing about a failed load once the dictation was discarded", async () => {
    let refuse: (cause: Error) => void = () => undefined;
    engine.prepare.mockReturnValueOnce(
      new Promise((_resolve, reject) => {
        refuse = reject;
      })
    );
    const { result } = await renderReady();
    act(() => result.current.start());
    await waitFor(() => expect(result.current.phase).toBe("recording"));
    act(() => result.current.cancel());
    await act(async () => refuse(new Error("GPU out of memory")));
    expect(result.current.engine.step).toBe("closed");
  });
});
