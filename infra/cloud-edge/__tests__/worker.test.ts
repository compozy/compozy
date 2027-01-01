// SPDX-License-Identifier: FSL-1.1-MIT

import { createHash } from "node:crypto";
import { fileURLToPath, URL } from "node:url";
import { build } from "esbuild";
import { Miniflare } from "miniflare";
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { addressKey, publicRead, staleContainer } from "../src/policy";
import { RolloutHealth } from "../src/rollout-health";
import type { StubContainer } from "./stub-container";

type Stub = Pick<StubContainer, "reset" | "counts" | "edgeExports" | "checkPolicy">;
type Bindings = { CLOUD: { getByName(name: string): Stub } };

const ORIGIN = "https://cloud.compozy.com";
const APP_LINKS = "https://app.compozy.com";
const REVALIDATE = `${ORIGIN}/v1/computers/cmp_A/revalidate`;

describe("UT-128 cloud edge Worker", () => {
  let mf: Miniflare;
  let cloud0: Stub;
  let cloud1: Stub;

  beforeAll(async () => {
    const bundle = await build({
      entryPoints: [fileURLToPath(new URL("./stub-container.ts", import.meta.url))],
      bundle: true,
      format: "esm",
      external: ["cloudflare:workers"],
      write: false,
    });
    const entry = bundle.outputFiles[0];
    if (!entry) throw new Error("Missing edge Worker bundle");

    const workerName = "cloud-edge-test";
    mf = new Miniflare({
      // Per-request cf overrides travel in an HTTP header and cannot carry Unicode.
      cf: { city: "東京", region: "Tokyo", country: "JP" },
      enableDevRegistry: false,
      workers: [
        {
          config: {
            name: workerName,
            compatibilityDate: "2026-07-30",
            manifest: {
              mainModule: "worker.js",
              modules: { "worker.js": { type: "esm", contents: entry.text } },
            },
            env: {
              CLOUD: { type: "durable-object", worker: workerName, exportName: "StubContainer" },
            },
            exports: { StubContainer: { type: "durable-object", storage: "sqlite" } },
          },
        },
      ],
    });
    const { CLOUD } = await mf.getBindings<Bindings>(workerName);
    cloud0 = CLOUD.getByName("cloud-0");
    cloud1 = CLOUD.getByName("cloud-1");
  });

  afterAll(async () => {
    await mf?.dispose();
  });

  beforeEach(async () => {
    await Promise.all([cloud0.reset(true, 200), cloud1.reset(true, 200)]);
  });

  it("routes a control WebSocket and computer-key requests to the same instance", async () => {
    const revalidation = await mf.dispatchFetch(REVALIDATE, { method: "POST" });
    const { instance } = (await revalidation.json()) as { instance: string };
    expect(["cloud-0", "cloud-1"]).toContain(instance);

    for (let attempt = 0; attempt < 2; attempt += 1) {
      const response = await mf.dispatchFetch(`${ORIGIN}/v1/computers/control?computer_id=cmp_A`, {
        headers: { Upgrade: "websocket" },
      });
      expect(response.status).toBe(101);
      const socket = response.webSocket;
      if (!socket) throw new Error("Missing control WebSocket");
      try {
        socket.accept();
        const message = new Promise(resolve => {
          socket.addEventListener("message", event => resolve(event.data), { once: true });
        });
        socket.send("which instance?");
        await expect(message).resolves.toBe(instance);
      } finally {
        socket.close();
      }

      const tunnel = await mf.dispatchFetch(`${ORIGIN}/v1/computers/cmp_A/tunnel`, {
        method: "POST",
      });
      expect(await tunnel.json()).toMatchObject({ instance });

      const redeem = await mf.dispatchFetch(`${ORIGIN}/v1/browser/token?computer_id=cmp_A`, {
        method: "POST",
      });
      expect(await redeem.json()).toMatchObject({ instance });
    }
  });

  it("sends other routes to whichever instance is ready", async () => {
    for (const ready of ["cloud-0", "cloud-1"]) {
      await Promise.all([
        cloud0.reset(ready === "cloud-0", ready === "cloud-0" ? 200 : 503),
        cloud1.reset(ready === "cloud-1", ready === "cloud-1" ? 200 : 503),
      ]);
      const response = await mf.dispatchFetch(`${ORIGIN}/v1/account`);
      expect(response.status).toBe(200);
      expect(await response.json()).toMatchObject({ instance: ready });
    }
  });

  it("tries the secondary instance once when the preferred instance is unready", async () => {
    const initial = await mf.dispatchFetch(REVALIDATE, { method: "POST" });
    const { instance } = (await initial.json()) as { instance: string };
    const [preferred, alternate] = instance === "cloud-0" ? [cloud0, cloud1] : [cloud1, cloud0];
    await Promise.all([preferred.reset(false, 200), alternate.reset(true, 200)]);

    const response = await mf.dispatchFetch(REVALIDATE, {
      method: "POST",
      body: JSON.stringify({ nonce: "signed-body" }),
    });

    expect(response.status).toBe(200);
    expect(await response.json()).toMatchObject({
      instance: instance === "cloud-0" ? "cloud-1" : "cloud-0",
      method: "POST",
      body: '{"nonce":"signed-body"}',
    });
    expect(await preferred.counts()).toEqual({ probes: 1, requests: 0 });
    expect(await alternate.counts()).toEqual({ probes: 1, requests: 1 });
  });

  it("returns 503 with Retry-After when both instances are unready", async () => {
    await Promise.all([cloud0.reset(false, 200), cloud1.reset(false, 200)]);

    const response = await mf.dispatchFetch(`${ORIGIN}/v1/session/refresh`, { method: "POST" });

    expect(response.status).toBe(503);
    expect(Number(response.headers.get("retry-after"))).toBeGreaterThan(0);
    expect(await response.json()).toEqual({ code: "cloud_unavailable" });
    expect(await cloud0.counts()).toEqual({ probes: 1, requests: 0 });
    expect(await cloud1.counts()).toEqual({ probes: 1, requests: 0 });
  });

  it.each(["GET", "POST"])("preserves a replica 429 for %s without retry", async method => {
    await Promise.all([cloud0.reset(true, 429), cloud1.reset(true, 429)]);

    const response = await mf.dispatchFetch(`${ORIGIN}/v1/session/refresh`, { method });

    expect(response.status).toBe(429);
    expect(response.headers.get("Retry-After")).toBe("30");
    expect(await response.text()).toBe("rate limited");
    const [first, second] = await Promise.all([cloud0.counts(), cloud1.counts()]);
    expect(first.requests + second.requests).toBe(1);
  });

  it("passes through an application 503 without replaying the request", async () => {
    await Promise.all([cloud0.reset(true, 503), cloud1.reset(true, 503)]);

    const response = await mf.dispatchFetch(`${ORIGIN}/v1/session/refresh`, {
      method: "POST",
      body: "refresh",
    });

    expect(response.status).toBe(503);
    expect(await response.json()).toMatchObject({ body: "refresh" });
    const [first, second] = await Promise.all([cloud0.counts(), cloud1.counts()]);
    expect(first.requests + second.requests).toBe(1);
    expect(first.probes + second.probes).toBe(1);
  });

  it("does not check an instance again for each request of a burst", async () => {
    const reads = 20;
    for (let sent = 0; sent < reads; sent += 1) {
      const response = await mf.dispatchFetch(`${ORIGIN}/v1/account`);
      expect(response.status).toBe(200);
      await response.arrayBuffer();
    }
    const [first, second] = await Promise.all([cloud0.counts(), cloud1.counts()]);
    expect(first.requests + second.requests).toBe(reads);
    expect(first.probes + second.probes).toBeLessThan(reads);
  });

  it.each([
    { failure: "closes", status: 503 },
    { failure: "exited", status: 0 },
  ])("moves a read when an instance $failure after its last check", async ({ status }) => {
    const initial = await mf.dispatchFetch(REVALIDATE, { method: "POST" });
    const { instance } = (await initial.json()) as { instance: string };
    const [preferred, alternate] = instance === "cloud-0" ? [cloud0, cloud1] : [cloud1, cloud0];
    await Promise.all([preferred.reset(false, status), alternate.reset(true, 200)]);

    const response = await mf.dispatchFetch(`${ORIGIN}/v1/computers/control?computer_id=cmp_A`, {
      headers: { Upgrade: "websocket" },
    });

    expect(response.status).toBe(101);
    response.webSocket?.accept();
    response.webSocket?.close();
    expect((await alternate.counts()).requests).toBe(1);
  });

  it("never sends an interrupted write to the other instance", async () => {
    const initial = await mf.dispatchFetch(REVALIDATE, { method: "POST" });
    const { instance } = (await initial.json()) as { instance: string };
    const [preferred, alternate] = instance === "cloud-0" ? [cloud0, cloud1] : [cloud1, cloud0];
    await Promise.all([preferred.reset(true, 0), alternate.reset(true, 200)]);

    const response = await mf.dispatchFetch(REVALIDATE, { method: "POST" });

    expect(response.status).toBe(503);
    expect(await response.json()).toEqual({ code: "cloud_unavailable" });
    expect(await alternate.counts()).toEqual({ probes: 0, requests: 0 });
  });

  it("derives the client IP and coarse location at the edge", async () => {
    const response = await mf.dispatchFetch(`${ORIGIN}/v1/device-flow`, {
      method: "POST",
      headers: {
        "CF-Connecting-IP": "203.0.113.7",
        "X-Compozy-Client-IP": "192.0.2.11",
        "X-Compozy-Location": "spoofed",
        "CF-Container-Target-Port": "12345",
        "X-Compozy-Maintenance-Token": "never-forward",
        "X-Compozy-Edge-Generation": "500",
      },
    });
    const { headers } = (await response.json()) as { headers: Record<string, string> };

    expect(headers["x-compozy-client-ip"]).toBe("203.0.113.7");
    expect(decodeURIComponent(headers["x-compozy-location"] ?? "")).toBe("東京, Tokyo, JP");
    expect(headers).not.toHaveProperty("cf-container-target-port");
    expect(headers).not.toHaveProperty("x-compozy-maintenance-token");
    expect(headers).not.toHaveProperty("x-compozy-edge-generation");
  });

  it("removes caller-supplied metadata when Cloudflare metadata is absent", async () => {
    // The public Miniflare gateway injects the loopback peer IP when it is absent.
    const worker = await mf.getWorker();
    const response = await worker.fetch(`${ORIGIN}/v1/account`, {
      headers: { "X-Compozy-Client-IP": "192.0.2.11", "X-Compozy-Location": "spoofed" },
      // Miniflare merges overrides with its default geography before serializing cf.
      cf: { city: undefined, region: undefined, country: undefined },
    });
    const { headers } = (await response.json()) as { headers: Record<string, string> };
    expect(headers).not.toHaveProperty("x-compozy-client-ip");
    expect(headers).not.toHaveProperty("x-compozy-location");
  });

  it("refreshes only stale settings when the container stops", () => {
    expect(staleContainer(true, "50", "100")).toBe(false);
    expect(staleContainer(false, "50", "100")).toBe(true);
    expect(staleContainer(false, "100", "100")).toBe(false);
    expect(staleContainer(false, "101", "100")).toBe(false);
  });

  it("keeps public traffic out of maintenance and meters requests by network", async () => {
    expect(await cloud0.checkPolicy("drain", "smoke", false)).toBe(503);
    expect(await cloud0.checkPolicy("hold", "wrong", false)).toBe(503);
    expect(await cloud0.checkPolicy("hold", "shorter-token", false)).toBe(503);
    expect(await cloud0.checkPolicy("hold", "smoke", false)).toBe(200);
    expect(await cloud0.checkPolicy("", "", true)).toBe(429);
    expect(addressKey("2001:db8::a")).toBe(addressKey("2001:0db8:0:0:1::1"));
    expect(addressKey("2001:db8::a")).not.toBe(addressKey("2001:db8:0:1::a"));
  });

  it("shields browser clients and does not replay a failed write", async () => {
    await Promise.all([cloud0.reset(true, 500), cloud1.reset(true, 500)]);
    const response = await mf.dispatchFetch(ORIGIN + "/v1/auth/callback/apple?code=private", {
      method: "POST",
      headers: { Accept: "text/html", "Accept-Language": "pt-BR" },
    });
    expect(response.status).toBe(503);
    expect(response.headers.get("Strict-Transport-Security")).toBe("max-age=31536000");
    const page = await response.text();
    expect(page).toContain("Tentar novamente");
    expect(page).not.toContain("private");
    expect(page).not.toContain("internal proxy details");
    expect((await cloud0.counts()).requests + (await cloud1.counts()).requests).toBe(1);
  });

  it("redirects plain HTTP reads and refuses writes", async () => {
    const worker = await mf.getWorker();
    const url = "http://cloud.compozy.com/activate";
    const redir = await worker.fetch(url, { redirect: "manual" });
    expect(redir.status).toBe(308);
    expect(redir.headers.get("Location")).toBe(ORIGIN + "/activate");
    const write = await worker.fetch(url, { method: "POST" });
    expect(write.status).toBe(400);
    expect(await write.json()).toEqual({ code: "https_required" });
  });

  it("limits edge caching to public resources", async () => {
    for (const path of [
      "/v1/account",
      "/.well-known/jwks.json",
      "/healthz",
      "/v1/gate-policy?test=1",
    ]) {
      const url = new URL(path, ORIGIN);
      expect(publicRead(new Request(url), url)).toBe(false);
    }
    const asset = ORIGIN + "/brand/example.svg";
    const first = await mf.dispatchFetch(asset);
    expect(await first.text()).toBe("logo");
    const second = await mf.dispatchFetch(asset);
    expect(await second.text()).toBe("logo");
    expect((await cloud0.counts()).requests + (await cloud1.counts()).requests).toBe(1);
  });

  // UT-028. The hashes are those of the files that app.compozy.com served before this Worker.
  it.each([
    {
      path: "/.well-known/apple-app-site-association",
      sha256: "290d2a551f41df39085a83c2f47aa31b7d505f39a61d9de00f8dcdb2af818913",
      names: ["2TRP2P2Q2A.com.compozy.app", "2TRP2P2Q2A.com.compozy.app.preview"],
    },
    {
      path: "/.well-known/assetlinks.json",
      sha256: "2d6456dffbb4a90644a1c7acb13de5579848b4688eb55b2ff07a98e184b1b8fa",
      names: ["com.compozy.app", "com.compozy.app.preview"],
    },
  ])("serves $path for both apps without a container", async ({ path, sha256, names }) => {
    await Promise.all([cloud0.reset(false, 503), cloud1.reset(false, 503)]);
    const response = await mf.dispatchFetch(APP_LINKS + path);
    expect(response.status).toBe(200);
    expect(response.headers.get("Content-Type")).toBe("application/json");
    expect(response.headers.get("Cache-Control")).toBe("public, max-age=300");
    const body = await response.text();
    expect(createHash("sha256").update(body).digest("hex")).toBe(sha256);
    for (const name of names) expect(body).toContain(`"${name}"`);
    expect(await cloud0.counts()).toEqual({ probes: 0, requests: 0 });
    expect(await cloud1.counts()).toEqual({ probes: 0, requests: 0 });
  });

  it("serves the link files only on their host, and nothing else there", async () => {
    const callback = await mf.dispatchFetch(`${APP_LINKS}/auth/callback?code=private`);
    expect(callback.status).toBe(404);
    expect(await callback.text()).toBe("");
    const write = await mf.dispatchFetch(`${APP_LINKS}/.well-known/assetlinks.json`, {
      method: "POST",
    });
    expect(write.status).toBe(405);
    expect((await cloud0.counts()).requests + (await cloud1.counts()).requests).toBe(0);

    const cloud = await mf.dispatchFetch(`${ORIGIN}/.well-known/assetlinks.json`);
    expect(await cloud.json()).toHaveProperty("instance");
  });

  it("probes both instances from the scheduled handler", async () => {
    const worker = await mf.getWorker();
    await worker.scheduled({ cron: "* * * * *" });
    expect(await cloud0.counts()).toEqual({ probes: 1, requests: 0 });
    expect(await cloud1.counts()).toEqual({ probes: 1, requests: 0 });
  });

  it("exposes just the Worker handlers and Container class", async () => {
    expect(await cloud0.edgeExports()).toEqual({
      module: ["CloudContainer", "default"],
      handler: ["fetch", "scheduled"],
    });
  });
});

describe("Cloud deployment health checks", () => {
  const revision = "private-revision";
  const generation = "private-generation";

  function reply(instance: string, overrides: Record<string, string> = {}, status = 200) {
    return new Response(JSON.stringify({ status: "ok", detail: "private-content" }), {
      status,
      headers: {
        "X-Compozy-Cloud-Instance": instance,
        "X-Compozy-Cloud-Revision": revision,
        "X-Compozy-Cloud-Settings": generation,
        ...overrides,
      },
    });
  }

  it("requires a recent matching reply from each named replica", async () => {
    const check = new RolloutHealth(revision, generation);
    const clock = vi.spyOn(Date, "now").mockReturnValue(100_000);
    try {
      expect(await check.observe(reply("cloud-1"))).toBe(false);
      expect(await check.observe(reply("cloud-1"))).toBe(false);
      expect(check.failure()).toContain("cloud-0 no-response last-match=never");
      clock.mockReturnValue(160_001);
      expect(await check.observe(reply("cloud-0"))).toBe(false);
      expect(check.failure()).toContain(
        "cloud-1 health=ok revision=match settings=match last-match=expired"
      );
      clock.mockReturnValue(220_001);
      expect(await check.observe(reply("cloud-1"))).toBe(true);
    } finally {
      clock.mockRestore();
    }
  });

  it("distinguishes a stale generation from a missing revision without logging response data", async () => {
    const check = new RolloutHealth(revision, generation);
    const stale = reply("cloud-0", { "X-Compozy-Cloud-Settings": "private-older" });
    expect(await check.observe(stale)).toBe(false);
    expect(await check.observe(reply("cloud-1"))).toBe(false);
    expect(check.failure()).toContain("Missing deployed revision or settings from cloud-0.");
    expect(check.failure()).toContain(
      "cloud-0 health=ok revision=match settings=mismatch last-match=never"
    );
    expect(check.failure()).toContain(
      "cloud-1 health=ok revision=match settings=match last-match=recent"
    );

    expect(check.failure()).not.toContain("private");
    const older = reply("cloud-0", { "X-Compozy-Cloud-Revision": "private-older" });
    older.headers.delete("X-Compozy-Cloud-Settings");
    expect(await check.observe(older)).toBe(false);
    expect(check.failure()).toContain("cloud-0 health=ok revision=mismatch settings=missing");
    const missing = reply("cloud-0");
    missing.headers.delete("X-Compozy-Cloud-Revision");
    expect(await check.observe(missing)).toBe(false);
    expect(await check.observe(reply("private-name"))).toBe(false);
    expect(await check.observe(undefined)).toBe(false);
    const report = check.failure();
    expect(report).toContain("cloud-0 health=ok revision=missing settings=match");
    expect(report).toContain("unidentified-reply=true request-failed=true");
    expect(report).not.toContain("private");
  });

  it("rejects unhealthy replies and hides malformed health data", async () => {
    const check = new RolloutHealth(revision, generation);
    expect(await check.observe(reply("cloud-1"))).toBe(false);
    expect(await check.observe(reply("cloud-0", {}, 503))).toBe(false);
    expect(check.failure()).toContain("cloud-0 health=http-error");
    const headers = reply("cloud-0").headers;
    expect(await check.observe(new Response('{"status":"private-status"}', { headers }))).toBe(
      false
    );
    expect(check.failure()).toContain("cloud-0 health=unhealthy");
    await expect(check.observe(new Response("private-error", { headers }))).rejects.toThrow(
      "cloud-0 health=invalid-body"
    );
    expect(check.failure()).not.toContain("private");
  });
});
