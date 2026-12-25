// SPDX-License-Identifier: FSL-1.1-MIT

import { Container } from "@cloudflare/containers";
import { Readiness } from "./readiness";

export class CloudContainer extends Container<Env> {
  override defaultPort = 8080;
  override sleepAfter = "24h";
  override enableInternet = true;

  constructor(ctx: ConstructorParameters<typeof Container<Env>>[0], env: Env) {
    const bindings = Object.fromEntries(
      Object.entries(env).filter(
        ([name, value]) =>
          typeof value === "string" &&
          (name.startsWith("COMPOZY_CLOUD_") ||
            name === "STRIPE_PRICE_PRO_MONTHLY" ||
            name === "STRIPE_PRICE_PRO_ANNUAL")
      )
    );
    const envVars = { ...bindings, COMPOZY_CLOUD_INSTANCE: ctx.id.name ?? ctx.id.toString() };
    super(ctx, env, { envVars });
  }
}

interface Env {
  CLOUD: DurableObjectNamespace<CloudContainer>;
}

const POOL_SIZE = 2;
const CHECK_TIMEOUT_MS = 2_000;
const readiness = new Readiness();

function computerId(request: Request): string | undefined {
  const url = new URL(request.url);
  if (
    (request.method === "GET" &&
      url.pathname === "/v1/computers/control" &&
      request.headers.get("upgrade")?.toLowerCase() === "websocket") ||
    (request.method === "POST" && url.pathname === "/v1/browser/token")
  ) {
    return url.searchParams.get("computer_id") ?? undefined;
  }

  const match = /^\/v1\/computers\/(cmp_[^/]+)(?:\/(revalidate|tunnel))?$/.exec(url.pathname);
  if (match && request.method === (match[2] ? "POST" : "PATCH")) {
    return match[1];
  }
}

function firstInstance(id: string | undefined): number {
  if (!id) return Math.floor(Math.random() * POOL_SIZE);

  // FNV-1a over the ASCII computer ID.
  let hash = 0x811c9dc5;
  for (let index = 0; index < id.length; index += 1) {
    hash = Math.imul(hash ^ id.charCodeAt(index), 0x01000193);
  }
  return (hash >>> 0) % POOL_SIZE;
}

function forwardedRequest(request: Request): Request {
  const headers = new Headers(request.headers);
  headers.delete("cf-container-target-port");

  const clientIp = request.headers.get("CF-Connecting-IP");
  const location = [request.cf?.city, request.cf?.region, request.cf?.country]
    .filter((part): part is string => typeof part === "string" && part.length > 0)
    .map(encodeURIComponent)
    .join(", ");
  for (const [name, value] of [
    ["X-Compozy-Client-IP", clientIp],
    ["X-Compozy-Location", location],
  ] as const) {
    if (value) headers.set(name, value);
    else headers.delete(name);
  }

  return new Request(request, { headers, redirect: "manual" });
}

function unavailable(): Response {
  return Response.json(
    { code: "cloud_unavailable" },
    { status: 503, headers: { "Retry-After": "5", "Cache-Control": "no-store" } }
  );
}

export default {
  async fetch(request, env) {
    // Only a read can go to a second instance after the first one received it.
    const isRead = request.method === "GET" || request.method === "HEAD";
    const first = firstInstance(computerId(request));
    for (let offset = 0; offset < POOL_SIZE; offset += 1) {
      const name = `cloud-${(first + offset) % POOL_SIZE}`;
      const container = env.CLOUD.getByName(name);
      const isRecent = isRead && readiness.isRecent(name);
      if (!isRecent && !(await readiness.check(name, container, CHECK_TIMEOUT_MS))) continue;

      try {
        const response = await container.fetch(forwardedRequest(request));
        // A 503 after an old check can come from an instance that closes. A ready instance sent its own answer.
        if (
          !isRecent ||
          response.status !== 503 ||
          (await readiness.check(name, container, CHECK_TIMEOUT_MS))
        ) {
          return response;
        }
        await response.body?.cancel();
      } catch {
        readiness.forget(name);
        // An interrupted write may already have committed.
        if (!isRead) return unavailable();
      }
    }

    return unavailable();
  },

  async scheduled(_controller, env) {
    await Promise.all(
      Array.from({ length: POOL_SIZE }, async (_, index) => {
        const name = `cloud-${index}`;
        if (!(await readiness.check(name, env.CLOUD.getByName(name), 10_000))) {
          console.warn("Cloud container failed its scheduled health check", { instance: name });
        }
      })
    );
  },
} satisfies ExportedHandler<Env>;
