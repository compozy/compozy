import { HttpResponse, http, type HttpHandler } from "msw";

import type {
  ProviderProxyConnectRequest,
  ProviderProxyPatch,
  ProviderProxyStatus,
  ProviderUsageEnvelope,
} from "../types";

import { defaultUsageEnvelope } from "./fixtures";
import {
  changedProxyStatus,
  connectedProxyStatus,
  disconnectedProxyStatus,
  proxyStatus,
} from "./proxy-fixtures";

// Plain `http` handlers: the stream is a raw SSE response and story overrides
// swap one envelope across every read, which the typed mock cannot express.

const encoder = new TextEncoder();

/** An SSE response that sends the connect-time `ready` frame and stays open. */
export function providerUsageStreamResponse(revision = 14, bootId = "b_storybook"): Response {
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(
        encoder.encode(`event: ready\ndata: ${JSON.stringify({ revision, boot_id: bootId })}\n\n`)
      );
    },
  });
  return new Response(stream, {
    status: 200,
    headers: {
      "Cache-Control": "no-cache",
      Connection: "keep-alive",
      "Content-Type": "text/event-stream",
    },
  });
}

/**
 * Handlers serving one envelope for every read and refresh, and one state of the provider proxy
 * (story overrides swap them). A change of the proxy stays until the story loads again.
 */
export function providerUsageHandlers(
  envelope: () => ProviderUsageEnvelope = () => defaultUsageEnvelope(Date.now()),
  proxy: () => ProviderProxyStatus = proxyStatus
): HttpHandler[] {
  let changed: ProviderProxyStatus | null = null;
  const current = () => changed ?? proxy();
  const change = (next: ProviderProxyStatus) => {
    changed = next;
    return HttpResponse.json(next);
  };
  return [
    http.get("*/api/provider-proxy", () => HttpResponse.json(current())),
    http.post("*/api/provider-proxy/check", () => HttpResponse.json(current())),
    http.post("*/api/provider-proxy/accounts/:accountId/recheck", () =>
      HttpResponse.json(current())
    ),
    http.put("*/api/provider-proxy", async ({ request }) => {
      const { base_url } = (await request.json()) as ProviderProxyConnectRequest;
      return change(connectedProxyStatus({ base_url }));
    }),
    http.patch("*/api/provider-proxy", async ({ request }) =>
      change(changedProxyStatus(current(), (await request.json()) as ProviderProxyPatch))
    ),
    http.delete("*/api/provider-proxy", () => change(disconnectedProxyStatus())),
    http.get("*/api/provider-usage/stream", () => providerUsageStreamResponse()),
    http.get("*/api/provider-usage/providers/:providerId", ({ params }) => {
      const current = envelope();
      const target = current.targets.find(entry => entry.provider_id === params.providerId);
      if (!target) {
        return HttpResponse.json(
          {
            error: `provider "${String(params.providerId)}" not found`,
            code: "provider_not_found",
          },
          { status: 404 }
        );
      }
      return HttpResponse.json({ ...current, tray: null, targets: [target] });
    }),
    http.post("*/api/provider-usage/refresh", () => HttpResponse.json(envelope())),
    http.get("*/api/provider-usage", () => HttpResponse.json(envelope())),
  ];
}

export const handlers: HttpHandler[] = providerUsageHandlers();
