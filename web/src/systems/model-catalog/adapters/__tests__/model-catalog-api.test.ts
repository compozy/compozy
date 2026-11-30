import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";

import {
  getModelSourceStatus,
  listAllModels,
  ModelCatalogApiError,
  refreshAllModels,
} from "../model-catalog-api";

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("listAllModels (aggregate catalog GET)", () => {
  it("Routes aggregate reads, readiness status, and refresh to the selected computer", async () => {
    const local = "local";
    const remote = "cmp_catalog";
    for (const computerId of [local, remote]) {
      vi.mocked(globalThis.fetch).mockReset();
      const prefix = computerId === local ? "" : `/c/${remote}`;
      const catalog = {
        models: [{ provider_id: "codex", model_id: "gpt-shared", display_name: computerId }],
      };
      mockJsonResponse(catalog);
      expect(await listAllModels({ view: "all" }, undefined, computerId)).toEqual(catalog);
      expect(new URL(fetchRequest().url).pathname).toBe(`${prefix}/api/model-catalog/models`);

      mockJsonResponse({ sources: [] });
      await getModelSourceStatus(undefined, computerId);
      expect(new URL(fetchRequest(1).url).pathname).toBe(
        `${prefix}/api/model-catalog/sources/status`
      );

      mockJsonResponse({ sources: [] });
      await refreshAllModels({ force: true }, undefined, computerId);
      expect(new URL(fetchRequest(2).url).pathname).toBe(
        `${prefix}/api/model-catalog/models/refresh`
      );
      expect(fetchRequest(2).method).toBe("POST");
    }
  });

  it("Should GET the aggregate endpoint with the exact view + include_stale query", async () => {
    mockJsonResponse({ models: [] });

    await listAllModels({ view: "all", includeStale: true });

    const request = fetchRequest();
    const url = new URL(request.url);
    expect(request.method).toBe("GET");
    expect(url.pathname).toBe("/api/model-catalog/models");
    expect(url.searchParams.get("view")).toBe("all");
    expect(url.searchParams.get("include_stale")).toBe("true");
    // No per-provider fan-out: the aggregate carries no provider_id by default.
    expect(url.searchParams.get("provider_id")).toBeNull();
  });

  it("Should issue a bare aggregate GET when no query is supplied", async () => {
    mockJsonResponse({ models: [] });

    await listAllModels({});

    const url = new URL(fetchRequest().url);
    expect(url.pathname).toBe("/api/model-catalog/models");
    expect([...url.searchParams.keys()]).toEqual([]);
  });

  it("Should forward the AbortSignal to the aggregate request", async () => {
    mockJsonResponse({ models: [] });
    const controller = new AbortController();

    await listAllModels({ view: "all" }, controller.signal);

    const request = fetchRequest();
    expect(request.signal).toBeInstanceOf(AbortSignal);
    expect(request.signal.aborted).toBe(false);
    controller.abort();
    expect(request.signal.aborted).toBe(true);
  });

  it("Should return the aggregate payload on success", async () => {
    const payload = {
      models: [{ provider_id: "codex", model_id: "gpt-5.6" }],
    };
    mockJsonResponse(payload);

    const result = await listAllModels({ view: "all" });
    expect(result).toEqual(payload);
  });

  it("Should throw a typed ModelCatalogApiError carrying the response status on failure", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(JSON.stringify({ error: "forbidden" }), {
        status: 403,
        headers: { "Content-Type": "application/json" },
      })
    );

    const error = await listAllModels({ view: "all" }).catch(caught => caught);
    expect(error).toBeInstanceOf(ModelCatalogApiError);
    expect((error as ModelCatalogApiError).status).toBe(403);
  });
});

describe("refreshAllModels (aggregate catalog refresh)", () => {
  it("Should POST the aggregate refresh endpoint with the exact force body", async () => {
    mockJsonResponse({ models: [] });

    await refreshAllModels({ force: true, requestId: "req-1" });

    const request = fetchRequest();
    const url = new URL(request.url);
    expect(request.method).toBe("POST");
    expect(url.pathname).toBe("/api/model-catalog/models/refresh");
    expect(await request.clone().json()).toEqual({ force: true, request_id: "req-1" });
  });

  it("Should retain attributed source failures from a non-success refresh without exposing stderr", async () => {
    const sources = [
      { provider_id: "cursor", refresh_state: "failed", failure_reason: "auth_required" },
    ];
    mockJsonResponse(
      { sources, error: "discovery command failed: exit status 1" },
      { status: 500 }
    );
    const error = await refreshAllModels({}).catch(caught => caught);
    expect(error).toBeInstanceOf(ModelCatalogApiError);
    expect(error.sources).toEqual(sources);
    expect(error.message).toBe("Could not refresh the model list. Try again.");
  });

  it("Should POST an empty body when no refresh input is supplied", async () => {
    mockJsonResponse({ models: [] });

    await refreshAllModels({});

    expect(await fetchRequest().clone().json()).toEqual({});
  });

  it("Should throw a typed ModelCatalogApiError carrying the response status on failure", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    const error = await refreshAllModels({}).catch(caught => caught);
    expect(error).toBeInstanceOf(ModelCatalogApiError);
    expect((error as ModelCatalogApiError).status).toBe(500);
  });
});

describe("aggregate source status", () => {
  it("Should read shared source health and forward cancellation", async () => {
    const payload = { sources: [] };
    mockJsonResponse(payload);
    const controller = new AbortController();
    expect(await getModelSourceStatus(controller.signal)).toEqual(payload);
    expect(new URL(fetchRequest().url).pathname).toBe("/api/model-catalog/sources/status");
    controller.abort();
    expect(fetchRequest().signal.aborted).toBe(true);
  });
});
