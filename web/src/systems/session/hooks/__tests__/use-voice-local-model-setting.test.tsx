// Suite: the on-device dictation model row of the settings page
// Invariant: the row follows a download it did not start until the download ends, and a removal
// the daemon refuses is reported while the model stays listed for another try.
// Boundary IN: useVoiceLocalModelSetting, the voice adapter and TanStack Query.
// Boundary OUT: the network seam (fetch).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useVoiceLocalModelSetting } from "../use-voice-local-model-setting";

interface Daemon {
  model: { state: string; downloaded_bytes: number; total_bytes: number };
  reads: number;
  refuseRemoval: boolean;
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
      if (pathname !== "/api/voice/local-model") return json({ error: "unexpected" }, 404);
      if (request.method === "DELETE") {
        if (daemon.refuseRemoval) return json({ error: "model files are in use" }, 409);
        daemon.model = { ...daemon.model, state: "absent", downloaded_bytes: 0 };
        return json(daemon.model);
      }
      daemon.reads += 1;
      return json(daemon.model);
    })
  );
}

function renderSetting() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return renderHook(() => useVoiceLocalModelSetting(), { wrapper });
}

const total = 593_000_000;

describe("useVoiceLocalModelSetting", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("Should follow a running download until it finishes, then stop reading", async () => {
    const daemon: Daemon = {
      model: { state: "downloading", downloaded_bytes: 100_000_000, total_bytes: total },
      reads: 0,
      refuseRemoval: false,
    };
    stubDaemon(daemon);
    const { result } = renderSetting();
    await waitFor(() => expect(result.current.model?.state).toBe("downloading"));

    daemon.model = { state: "ready", downloaded_bytes: total, total_bytes: total };
    await waitFor(() => expect(result.current.model?.state).toBe("ready"), { timeout: 3_000 });
    const reads = daemon.reads;
    await act(async () => new Promise(resolve => setTimeout(resolve, 1_500)));
    expect(daemon.reads).toBe(reads);
  });

  it("Should report a refused removal and keep the model listed", async () => {
    const daemon: Daemon = {
      model: { state: "ready", downloaded_bytes: total, total_bytes: total },
      reads: 0,
      refuseRemoval: true,
    };
    stubDaemon(daemon);
    const { result } = renderSetting();
    await waitFor(() => expect(result.current.model?.state).toBe("ready"));

    act(() => result.current.remove());
    await waitFor(() => expect(result.current.removeError).toContain("in use"));
    expect(result.current.model?.state).toBe("ready");
    expect(result.current.removing).toBe(false);

    daemon.refuseRemoval = false;
    act(() => result.current.remove());
    await waitFor(() => expect(result.current.model?.state).toBe("absent"));
    expect(result.current.removeError).toBeUndefined();
  });
});
