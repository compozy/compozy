// Suite: dictation engine choice and the on-device model setup
// Invariant: a configured endpoint always wins; without one the browser engine is offered only where
// WebGPU runs it, nothing is downloaded before the operator agrees, and dictation starts by itself
// once the model is loaded, unless the operator closed the dialog or the composer stopped accepting
// prompts meanwhile. A dialog the operator hid stays hidden whatever the setup does afterwards.
// Boundary IN: useVoiceEngine, the voice adapter and TanStack Query.
// Boundary OUT: the network seam (fetch) and the browser engine module.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useVoiceEngine } from "../use-voice-engine";

const engine = vi.hoisted(() => ({
  supported: vi.fn(async () => true),
  prepare: vi.fn(async () => undefined),
  transcribe: vi.fn(async () => "texto local"),
}));

vi.mock("../../lib/voice-local-engine", async importOriginal => ({
  ...(await importOriginal<typeof import("../../lib/voice-local-engine")>()),
  localEngineSupported: engine.supported,
  prepareLocalEngine: engine.prepare,
  transcribeLocally: engine.transcribe,
}));

interface Daemon {
  endpoint: boolean;
  model: { state: string; downloaded_bytes: number; total_bytes: number; error?: string };
  downloads: number;
  /** When set, the download request waits for it and then fails. */
  downloadRefused?: Promise<void>;
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function stubDaemon(daemon: Daemon) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = input instanceof Request ? input : new Request(String(input), init);
      const { pathname } = new URL(request.url, "http://localhost");
      if (pathname === "/api/voice") {
        return json({ enabled: daemon.endpoint, max_bytes: 1 << 20, language: "pt" });
      }
      if (pathname === "/api/voice/local-model" && request.method === "POST") {
        daemon.downloads += 1;
        if (daemon.downloadRefused !== undefined) {
          await daemon.downloadRefused;
          return json({ error: "disk full" }, 507);
        }
        daemon.model = { ...daemon.model, state: "downloading" };
        return json(daemon.model, 202);
      }
      if (pathname === "/api/voice/local-model") return json(daemon.model);
      return json({ error: "unexpected" }, 404);
    })
  );
}

function renderEngine(onLoaded = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { onLoaded, ...renderHook(() => useVoiceEngine(undefined, onLoaded), { wrapper }) };
}

const absent = { state: "absent", downloaded_bytes: 0, total_bytes: 593_000_000 };

describe("useVoiceEngine", () => {
  beforeEach(() => {
    engine.supported.mockResolvedValue(true);
    engine.prepare.mockResolvedValue(undefined);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("Should use the configured endpoint and never touch the on-device model", async () => {
    const daemon: Daemon = { endpoint: true, model: absent, downloads: 0 };
    stubDaemon(daemon);
    const { result } = renderEngine();
    await waitFor(() => expect(result.current.kind).toBe("server"));
    expect(result.current.ready).toBe(true);
    expect(engine.supported).not.toHaveBeenCalled();
  });

  it("Should offer no dictation where the browser cannot run the model", async () => {
    engine.supported.mockResolvedValue(false);
    stubDaemon({ endpoint: false, model: absent, downloads: 0 });
    const { result } = renderEngine();
    await waitFor(() => expect(engine.supported).toHaveBeenCalled());
    expect(result.current.kind).toBe("none");
  });

  it("Should download only after consent and start dictation once the model is loaded", async () => {
    const daemon: Daemon = { endpoint: false, model: absent, downloads: 0 };
    stubDaemon(daemon);
    const { result, onLoaded } = renderEngine();
    await waitFor(() => expect(result.current.model?.state).toBe("absent"));
    expect(result.current.kind).toBe("local");
    expect(result.current.ready).toBe(false);

    act(() => result.current.offer());
    expect(result.current.step).toBe("offer");
    expect(daemon.downloads).toBe(0);

    act(() => result.current.accept());
    await waitFor(() => expect(result.current.step).toBe("downloading"));
    expect(daemon.downloads).toBe(1);

    daemon.model = { ...absent, state: "ready", downloaded_bytes: absent.total_bytes };
    await waitFor(
      () => {
        expect(onLoaded).toHaveBeenCalledTimes(1);
        expect(result.current.step).toBe("closed");
      },
      { timeout: 3_000 }
    );
    expect(engine.prepare).toHaveBeenCalled();
    expect(result.current.ready).toBe(true);

    await result.current.transcribe(new Blob(["opus"]), new AbortController().signal);
    expect(engine.transcribe).toHaveBeenCalledWith(expect.any(Blob), "pt", expect.anything());
  });

  it("Should show why a download failed and offer to try again", async () => {
    const daemon: Daemon = { endpoint: false, model: absent, downloads: 0 };
    stubDaemon(daemon);
    const { result } = renderEngine();
    await waitFor(() => expect(result.current.kind).toBe("local"));
    act(() => result.current.offer());
    act(() => result.current.accept());
    await waitFor(() => expect(result.current.step).toBe("downloading"));
    daemon.model = {
      ...absent,
      state: "failed",
      error: "content does not match the pinned digest",
    };
    await waitFor(() => expect(result.current.step).toBe("failed"), { timeout: 3_000 });
    expect(result.current.error).toContain("pinned digest");
  });

  it("Should not start dictation when the dialog was closed while the model loaded", async () => {
    let finishLoading = () => {};
    engine.prepare.mockReturnValue(
      new Promise<undefined>(resolve => {
        finishLoading = () => resolve(undefined);
      })
    );
    stubDaemon({ endpoint: false, model: { ...absent, state: "ready" }, downloads: 0 });
    const { result, onLoaded } = renderEngine();
    await waitFor(() => expect(result.current.ready).toBe(true));
    act(() => result.current.offer());
    act(() => result.current.accept());
    expect(result.current.step).toBe("loading");
    act(() => result.current.close());
    await act(async () => finishLoading());
    expect(onLoaded).not.toHaveBeenCalled();
  });

  it("Should not start dictation when the composer unmounted while the model loaded", async () => {
    let finishLoading = () => {};
    engine.prepare.mockReturnValue(
      new Promise<undefined>(resolve => {
        finishLoading = () => resolve(undefined);
      })
    );
    stubDaemon({ endpoint: false, model: { ...absent, state: "ready" }, downloads: 0 });
    const { result, onLoaded, unmount } = renderEngine();
    await waitFor(() => expect(result.current.ready).toBe(true));
    act(() => result.current.offer());
    act(() => result.current.accept());
    expect(result.current.step).toBe("loading");
    unmount();
    await act(async () => finishLoading());
    expect(onLoaded).not.toHaveBeenCalled();
  });

  it("Should keep a hidden dialog closed when the model then fails to load", async () => {
    let failLoading = () => {};
    engine.prepare.mockReturnValue(
      new Promise<undefined>((_, reject) => {
        failLoading = () => reject(new Error("WebGPU device lost"));
      })
    );
    stubDaemon({ endpoint: false, model: { ...absent, state: "ready" }, downloads: 0 });
    const { result } = renderEngine();
    await waitFor(() => expect(result.current.ready).toBe(true));
    act(() => result.current.offer());
    act(() => result.current.accept());
    act(() => result.current.close());
    await act(async () => failLoading());
    expect(result.current.step).toBe("closed");
    expect(result.current.error).toBe("");
  });

  it("Should keep a hidden dialog closed when the download request then fails", async () => {
    let refuse = () => {};
    const daemon: Daemon = {
      endpoint: false,
      model: absent,
      downloads: 0,
      downloadRefused: new Promise<void>(resolve => {
        refuse = resolve;
      }),
    };
    stubDaemon(daemon);
    const { result } = renderEngine();
    await waitFor(() => expect(result.current.kind).toBe("local"));
    act(() => result.current.offer());
    act(() => result.current.accept());
    await waitFor(() => expect(daemon.downloads).toBe(1));
    act(() => result.current.close());
    await act(async () => {
      refuse();
      await new Promise(resolve => setTimeout(resolve, 20));
    });
    expect(result.current.step).toBe("closed");
  });

  it("Should still show a load failure while the dialog stays open", async () => {
    engine.prepare.mockRejectedValue(new Error("WebGPU device lost"));
    stubDaemon({ endpoint: false, model: { ...absent, state: "ready" }, downloads: 0 });
    const { result } = renderEngine();
    await waitFor(() => expect(result.current.ready).toBe(true));
    act(() => result.current.offer());
    act(() => result.current.accept());
    await waitFor(() => expect(result.current.step).toBe("failed"));
    expect(result.current.error).toContain("device lost");
  });

  it("Should not start dictation when the prompt gate closed while the model loaded", async () => {
    let finishLoading = () => {};
    engine.prepare.mockReturnValue(
      new Promise<undefined>(resolve => {
        finishLoading = () => resolve(undefined);
      })
    );
    stubDaemon({ endpoint: false, model: { ...absent, state: "ready" }, downloads: 0 });
    const { result, onLoaded } = renderEngine();
    await waitFor(() => expect(result.current.ready).toBe(true));
    act(() => result.current.offer());
    act(() => result.current.accept());
    act(() => result.current.allowStart(false));
    await act(async () => finishLoading());
    expect(onLoaded).not.toHaveBeenCalled();
    expect(result.current.step).toBe("closed");
  });
});
