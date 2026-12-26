// SPDX-License-Identifier: FSL-1.1-MIT

import { DurableObject } from "cloudflare:workers";
import * as edge from "../src/worker";
import { MAINTENANCE_HEADER, refuseRequest } from "../src/policy";

export { default } from "../src/worker";

export class StubContainer extends DurableObject {
  #ready = true;
  #status = 200;
  #probes = 0;
  #requests = 0;

  /** A status of 0 ends each request with an error, as a container that exits does. */
  reset(ready: boolean, status: number): void {
    this.#ready = ready;
    this.#status = status;
    this.#probes = 0;
    this.#requests = 0;
  }

  counts() {
    return { probes: this.#probes, requests: this.#requests };
  }

  async checkPolicy(mode: string, token: string, limited: boolean) {
    const url = new URL("https://cloud.test/healthz");
    const request = new Request(url, {
      headers: { [MAINTENANCE_HEADER]: token, "CF-Connecting-IP": "203.0.113.7" },
    });
    const response = await refuseRequest(request, url, {
      EDGE_MAINTENANCE: mode,
      EDGE_MAINTENANCE_TOKEN: "smoke",
      REQUEST_LIMIT: { limit: async () => ({ success: !limited }) },
    });
    return response?.status ?? 200;
  }

  edgeExports() {
    return { module: Object.keys(edge).sort(), handler: Object.keys(edge.default).sort() };
  }

  override async fetch(request: Request): Promise<Response> {
    if (new URL(request.url).pathname === "/healthz") {
      this.#probes += 1;
      return new Response(null, { status: this.#ready ? 200 : 503 });
    }

    this.#requests += 1;
    if (this.#status === 0) throw new Error("The container exited.");
    if (this.#status === 500) return new Response("internal proxy details", { status: 500 });
    if (new URL(request.url).pathname === "/brand/example.svg") {
      return new Response("logo", {
        headers: { "Cache-Control": "public, max-age=3600", "Content-Type": "image/svg+xml" },
      });
    }
    const instance = this.ctx.id.name;
    if (this.#status === 429) {
      return new Response("rate limited", {
        status: 429,
        headers: { "X-Compozy-Cloud-Instance": instance ?? "", "Retry-After": "30" },
      });
    }

    if (this.#status === 200 && request.headers.get("upgrade")?.toLowerCase() === "websocket") {
      const { 0: client, 1: server } = new WebSocketPair();
      server.accept();
      server.addEventListener("message", () => server.send(instance ?? ""));
      return new Response(null, { status: 101, webSocket: client });
    }

    return Response.json(
      {
        instance,
        method: request.method,
        body: await request.text(),
        headers: Object.fromEntries(request.headers),
      },
      { status: this.#status, headers: { "X-Content-Type-Options": "nosniff" } }
    );
  }
}
