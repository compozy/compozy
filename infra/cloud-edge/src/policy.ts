// SPDX-License-Identifier: FSL-1.1-MIT

import en from "../../../packages/i18n/messages/native_cloud/en.json";
import pt from "../../../packages/i18n/messages/native_cloud/pt-BR.json";

export const SETTINGS_HEADER = "X-Compozy-Edge-Generation";
export const MAINTENANCE_HEADER = "X-Compozy-Maintenance-Token";

export interface EdgePolicy {
  COMPOZY_CLOUD_DEPLOYED_AT?: string;
  EDGE_MAINTENANCE?: string;
  EDGE_MAINTENANCE_TOKEN?: string;
  REQUEST_LIMIT?: RateLimit;
  WEBHOOK_LIMIT?: RateLimit;
}

export function staleContainer(
  running: boolean,
  current: string | undefined,
  requested: string | null
): boolean {
  return !running && Number(requested) > Number(current ?? 0);
}

function prefersHTML(request: Request): boolean {
  let html = 0;
  let json = 0;
  for (const item of request.headers.get("Accept")?.toLowerCase().split(",") ?? []) {
    const [media, ...parts] = item.trim().split(/\s*;\s*/);
    const q = Number(parts.find(part => part.startsWith("q="))?.slice(2) ?? 1);
    if (!(q > 0 && q <= 1)) continue;
    if (media === "text/html") html = Math.max(html, q);
    if (media === "application/json") json = Math.max(json, q);
  }
  return html > json;
}

export function unavailable(request: Request, delay = 5): Response {
  const headers = {
    "Retry-After": String(delay),
    "Cache-Control": "no-store",
    Vary: "Accept, Accept-Language",
    "X-Content-Type-Options": "nosniff",
  };
  if (!prefersHTML(request)) {
    return Response.json({ code: "cloud_unavailable" }, { status: 503, headers });
  }
  const portuguese = /^pt\b/i.test(request.headers.get("Accept-Language") ?? "");
  const { native_cloud_retry: retry, native_cloud_unavailable: message } = portuguese ? pt : en;
  const html = `<!doctype html><html lang="${portuguese ? "pt-BR" : "en"}"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${message}</title><main><h1>${message}</h1><a href="/activate">${retry}</a></main></html>`;
  return new Response(request.method === "HEAD" ? null : html, {
    status: 503,
    headers: {
      ...headers,
      "Content-Type": "text/html; charset=utf-8",
      "Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
      "Referrer-Policy": "no-referrer",
    },
  });
}

// Some Web Crypto implementations omit the Workers extension. Keep access closed there.
function supportsSafeComparison(
  subtle: SubtleCrypto
): subtle is SubtleCrypto & { timingSafeEqual(left: Uint8Array, right: Uint8Array): boolean } {
  return "timingSafeEqual" in subtle && typeof subtle.timingSafeEqual === "function";
}

function allowMaintenance(request: Request, env: EdgePolicy): boolean {
  if (!env.EDGE_MAINTENANCE) return true;
  if (env.EDGE_MAINTENANCE !== "hold" || !env.EDGE_MAINTENANCE_TOKEN) return false;
  const token = request.headers.get(MAINTENANCE_HEADER);
  if (!token) return false;
  const encoder = new TextEncoder();
  const supplied = encoder.encode(token);
  const expected = encoder.encode(env.EDGE_MAINTENANCE_TOKEN);
  return (
    supplied.byteLength === expected.byteLength &&
    supportsSafeComparison(crypto.subtle) &&
    crypto.subtle.timingSafeEqual(supplied, expected)
  );
}

export function addressKey(ip: string): string {
  if (!ip.includes(":")) return ip;
  const [before = "", after] = ip.split("::");
  const left = before ? before.split(":") : [];
  const right = after ? after.split(":") : [];
  const full = [
    ...left,
    ...Array<string>(Math.max(0, 8 - left.length - right.length)).fill("0"),
    ...right,
  ];
  return full
    .slice(0, 4)
    .map(part => parseInt(part, 16).toString(16))
    .join(":");
}

export async function refuseRequest(
  request: Request,
  url: URL,
  env: EdgePolicy
): Promise<Response | undefined> {
  if (url.protocol !== "https:") {
    if (request.method !== "GET" && request.method !== "HEAD") {
      return Response.json(
        { code: "https_required" },
        { status: 400, headers: { "Cache-Control": "no-store" } }
      );
    }
    url.protocol = "https:";
    return Response.redirect(url.href, 308);
  }
  if (!allowMaintenance(request, env)) return unavailable(request, 300);
  const webhook =
    request.method === "POST" && /^\/v1\/billing\/(stripe|revenuecat)-webhook$/.test(url.pathname);
  const limiter = webhook ? env.WEBHOOK_LIMIT : env.REQUEST_LIMIT;
  const ip = request.headers.get("CF-Connecting-IP");
  if (ip && limiter && !(await limiter.limit({ key: addressKey(ip) })).success) {
    return Response.json(
      { code: "rate_limited" },
      {
        status: 429,
        headers: { "Retry-After": "60", "Cache-Control": "no-store" },
      }
    );
  }
}

export function publicRead(request: Request, url: URL): boolean {
  return (
    request.method === "GET" &&
    !url.search &&
    !request.headers.has("Authorization") &&
    !request.headers.has(MAINTENANCE_HEADER) &&
    !request.headers.has("Range") &&
    (url.pathname === "/v1/gate-policy" ||
      url.pathname.startsWith("/auth-assets/") ||
      url.pathname.startsWith("/brand/"))
  );
}
