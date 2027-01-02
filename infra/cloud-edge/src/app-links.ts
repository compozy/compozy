// SPDX-License-Identifier: FSL-1.1-MIT

import appleAppSiteAssociation from "../../app-links/.well-known/apple-app-site-association" with { type: "text" };
import assetLinks from "../../app-links/.well-known/assetlinks.json" with { type: "text" };

/** The host that iOS and Android trust for the links of the phone app. */
export const APP_LINKS_HOST = "app.compozy.com";

const FILES: ReadonlyMap<string, string> = new Map([
  ["/.well-known/apple-app-site-association", appleAppSiteAssociation],
  // TypeScript gives the type of the JSON value to this import. The bundler gives its exact text.
  ["/.well-known/assetlinks.json", String(assetLinks)],
]);

const HEADERS = {
  "Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
  "Referrer-Policy": "no-referrer",
  "X-Content-Type-Options": "nosniff",
};

/** Serves the two link files. The host has no other page, and no request goes to a container. */
export function appLinks(request: Request, url: URL): Response {
  const file = FILES.get(url.pathname);
  if (file === undefined) return new Response(null, { status: 404, headers: HEADERS });
  if (request.method !== "GET" && request.method !== "HEAD") {
    return new Response(null, { status: 405, headers: { ...HEADERS, Allow: "GET, HEAD" } });
  }
  return new Response(request.method === "HEAD" ? null : file, {
    headers: {
      ...HEADERS,
      "Content-Type": "application/json",
      "Cache-Control": "public, max-age=300",
    },
  });
}
