import { apiBaseUrl, daemonFetch } from "@/lib/api-client";
import type { OperationRequestBody } from "@/lib/api-contract";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";

type Batch = OperationRequestBody<"recordClientPerformance">;
export type Timing = NonNullable<Batch["timings"]>[number];

export function localPerformanceEndpoint(): URL | undefined {
  const url = new URL("/api/client-performance", apiBaseUrl);
  if (isHostedBrowserMode() || !["http:", "https:"].includes(url.protocol)) return;
  if (["localhost", "127.0.0.1", "[::1]"].includes(url.hostname)) return url;
}

export async function sendTimings(endpoint: URL, timings: Timing[]): Promise<number> {
  const response = await daemonFetch(endpoint.href, {
    method: "POST",
    mode: "same-origin",
    redirect: "error",
    referrerPolicy: "no-referrer",
    keepalive: true,
    signal: AbortSignal.timeout(3000),
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ timings } satisfies Batch),
  });
  return response.status;
}
