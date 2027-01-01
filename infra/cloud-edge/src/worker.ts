// SPDX-License-Identifier: FSL-1.1-MIT

import { Container } from "@cloudflare/containers";
import { APP_LINKS_HOST, appLinks } from "./app-links";
import {
  type EdgePolicy,
  MAINTENANCE_HEADER,
  SETTINGS_HEADER,
  publicRead,
  refuseRequest,
  staleContainer,
  unavailable,
} from "./policy";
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

  override async fetch(request: Request): Promise<Response> {
    if (
      staleContainer(
        this.ctx.container?.running ?? false,
        this.env.COMPOZY_CLOUD_DEPLOYED_AT,
        request.headers.get(SETTINGS_HEADER)
      )
    ) {
      this.ctx.abort("Refresh container settings before startup");
      throw new Error("The container needs new settings");
    }
    const headers = new Headers(request.headers);
    headers.delete(SETTINGS_HEADER);
    return super.fetch(new Request(request, { headers }));
  }
}

interface Env extends EdgePolicy {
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

function forwardedRequest(request: Request, generation?: string): Request {
  const headers = new Headers(request.headers);
  headers.delete("cf-container-target-port");
  headers.delete(MAINTENANCE_HEADER);
  headers.delete(SETTINGS_HEADER);
  if (generation) headers.set(SETTINGS_HEADER, generation);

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

async function route(request: Request, env: Env): Promise<Response> {
  const isRead = request.method === "GET" || request.method === "HEAD";
  const first = firstInstance(computerId(request));
  for (let offset = 0; offset < POOL_SIZE; offset += 1) {
    const name = `cloud-${(first + offset) % POOL_SIZE}`;
    const container = env.CLOUD.getByName(name);
    const check = () =>
      readiness.check(name, container, CHECK_TIMEOUT_MS, env.COMPOZY_CLOUD_DEPLOYED_AT);
    const isRecent = isRead && readiness.isRecent(name);
    if (!isRecent && !(await check())) continue;

    try {
      const response = await container.fetch(
        forwardedRequest(request, env.COMPOZY_CLOUD_DEPLOYED_AT)
      );
      // Older replicas set nosniff before all handlers during a rolling update.
      const fromReplica =
        response.headers.get("X-Compozy-Cloud-Instance") === name ||
        response.headers.get("X-Content-Type-Options") === "nosniff";
      const proxyFailure = (response.status === 429 || response.status >= 500) && !fromReplica;
      if (!proxyFailure && (!isRecent || response.status !== 503 || (await check())))
        return response;
      if (proxyFailure)
        console.warn("Cloud proxy failed", { instance: name, status: response.status });
      await response.body?.cancel();
    } catch {
      // The proxy can also throw when an instance stops during a request.
    }
    readiness.forget(name);
    if (!isRead) return unavailable(request);
  }
  return unavailable(request);
}

function secure(response: Response): Response {
  if (response.webSocket) return response;
  const result = new Response(response.body, response);
  result.headers.set("Strict-Transport-Security", "max-age=31536000");
  return result;
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    // Maintenance of the cloud must not stop these files. Installed apps read them for sign-in.
    if (url.hostname === APP_LINKS_HOST && url.protocol === "https:") {
      return secure(appLinks(request, url));
    }
    const refusal = await refuseRequest(request, url, env);
    if (refusal) return secure(refusal);
    const cache = publicRead(request, url)
      ? await caches.open("compozy-public-v1").catch(() => undefined)
      : undefined;
    if (cache) {
      const cached = await cache.match(request).catch(() => undefined);
      if (cached) return secure(cached);
    }
    const response = await route(request, env);
    if (
      cache &&
      response.status === 200 &&
      !response.headers.has("Set-Cookie") &&
      response.headers.get("Cache-Control")?.startsWith("public,")
    ) {
      await cache
        .put(request, response.clone())
        .catch(() => console.warn("Cloud cache write failed"));
    }
    return secure(response);
  },

  async scheduled(_controller, env) {
    if (env.EDGE_MAINTENANCE && env.EDGE_MAINTENANCE !== "drain") return;
    await Promise.all(
      Array.from({ length: POOL_SIZE }, async (_, index) => {
        const name = `cloud-${index}`;
        const container = env.CLOUD.getByName(name);
        if (env.EDGE_MAINTENANCE === "drain") {
          readiness.forget(name);
          await container.stop();
          return;
        }
        if (!(await readiness.check(name, container, 10_000, env.COMPOZY_CLOUD_DEPLOYED_AT))) {
          console.warn("Cloud container failed its scheduled health check", { instance: name });
        }
      })
    );
  },
} satisfies ExportedHandler<Env>;
