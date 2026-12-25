// Suite: Real Settings → Labels manager lifecycle (UT-004)
// Invariant: Settings → Labels works with zero sessions, reorders via keyboard (Move down/up),
//            reports stale 409 conflicts inline until explicit Reload, and recovers archived labels
//            via the Archived view without any generic config save or restart.
// Owning layer: component (systems/session/components/session-labels)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { computerRegistryKeys } from "@/systems/computers";

import { SessionLabelSettings } from "../session-labels/session-label-settings";

function jsonResp(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

describe("SessionLabelSettings manager (UT-004)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should support zero sessions, keyboard reorder, stale 409 conflict + explicit Reload, and archive recovery without config restart (UT-004)", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    let revision = "c1";
    let groups = [
      { id: "g-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
    ];
    let labels = [
      {
        id: "l-urgent",
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: "g-prio",
        position: 0,
        archived: false,
      },
      {
        id: "l-high",
        name: "High",
        name_key: "high",
        color: "#F97316",
        group_id: "g-prio",
        position: 1,
        archived: false,
      },
    ];
    let archivedLabels: typeof labels = [];
    let forceStaleOnce = false;
    const editOps: Array<Record<string, unknown>> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default" }]);
      }
      if (url.includes("/api/computers")) {
        return jsonResp({ computers: [] });
      }
      if (url.includes("/api/session-labels/edits") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        editOps.push(body);
        if (forceStaleOnce) {
          forceStaleOnce = false;
          return jsonResp(
            { code: "session_label_stale", error: "Catalog changed in another window" },
            409
          );
        }
        if (body.op === "order_labels") {
          const ordered = (body.label_ids as string[]).map((id, idx) => ({
            ...labels.find(l => l.id === id)!,
            position: idx,
          }));
          labels = ordered;
          revision = "c2";
          return jsonResp({ revision, label_ids: ordered.map(l => l.id) });
        }
        if (body.op === "archive_label") {
          const target = labels.find(l => l.id === body.label_id)!;
          labels = labels.filter(l => l.id !== body.label_id);
          archivedLabels = [...archivedLabels, { ...target, archived: true }];
          revision = "c3";
          return jsonResp({ revision, label: { ...target, archived: true } });
        }
        if (body.op === "restore_label") {
          const target = archivedLabels.find(l => l.id === body.label_id)!;
          archivedLabels = archivedLabels.filter(l => l.id !== body.label_id);
          labels = [...labels, { ...target, archived: false }];
          revision = "c4";
          return jsonResp({ revision, label: { ...target, archived: false } });
        }
        return jsonResp({ revision });
      }
      if (url.includes("/api/session-labels") && method === "GET") {
        if (url.includes("archived=true")) {
          return jsonResp({
            revision,
            groups,
            labels: archivedLabels,
            page: { has_more: false, next_cursor: "" },
          });
        }
        return jsonResp({ revision, groups, labels });
      }
      return jsonResp({});
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    // Opens cleanly with zero sessions; no generic Save/Restart config button exists.
    expect(await screen.findByText("Urgent")).toBeInTheDocument();
    expect(screen.getByText("High")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Restart/i })).not.toBeInTheDocument();

    const priorityLabelOrder = () => {
      const section = screen.getByTestId("session-label-settings-section-g-prio");
      return Array.from(
        section.querySelectorAll<HTMLButtonElement>('button[id^="settings-label-edit-"]')
      ).map(btn => btn.textContent?.trim());
    };
    expect(priorityLabelOrder()).toEqual(["Urgent", "High"]);

    // Keyboard reorder: focus Actions for Urgent -> Enter -> ArrowDown to Move down -> Enter.
    const urgentActions = screen.getByRole("button", { name: /Actions for Urgent/i });
    urgentActions.focus();
    expect(urgentActions).toHaveFocus();
    await user.keyboard("{Enter}");
    const moveDownItem = await screen.findByRole("menuitem", { name: /Move down/i });
    // Navigate via ArrowDown until Move down has focus, then activate with Enter (no clicks).
    for (let step = 0; step < 3 && document.activeElement !== moveDownItem; step += 1) {
      await user.keyboard("{ArrowDown}");
    }
    expect(moveDownItem).toHaveFocus();
    await user.keyboard("{Enter}");

    await waitFor(() => expect(editOps.some(op => op.op === "order_labels")).toBe(true));
    expect(editOps.find(op => op.op === "order_labels")).toMatchObject({
      op: "order_labels",
      group_id: "g-prio",
      label_ids: ["l-high", "l-urgent"],
    });
    // Assert the reordered output is reflected in the rendered DOM, not just the outgoing request.
    await waitFor(() => expect(priorityLabelOrder()).toEqual(["High", "Urgent"]));
    expect(
      within(screen.getByTestId("session-label-settings-section-g-prio")).getByText("High")
    ).toBeVisible();
    // Focus stays on the initiating row actions trigger instead of dropping to document.body.
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Actions for Urgent/i })).toHaveFocus()
    );

    // Trigger stale 409 conflict on archive -> shows stale Reload banner, then explicit Reload clears it.
    forceStaleOnce = true;
    await user.click(screen.getByRole("button", { name: /Actions for High/i }));
    await user.click(await screen.findByRole("menuitem", { name: /Archive label/i }));
    expect(
      await screen.findByText(/Labels changed in another window\. Reload before editing\./i)
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /^Reload$/i }));
    await waitFor(() =>
      expect(
        screen.queryByText(/Labels changed in another window\. Reload before editing\./i)
      ).not.toBeInTheDocument()
    );

    // Archive recovery: archive High, switch to Archived tab, click Restore, confirm back in Active.
    await user.click(screen.getByRole("button", { name: /Actions for High/i }));
    await user.click(await screen.findByRole("menuitem", { name: /Archive label/i }));
    await waitFor(() => expect(screen.queryByText("High")).not.toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: /^Archived$/i }));
    expect(await screen.findByText("High")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /^Restore$/i }));
    await waitFor(() => expect(screen.queryByText("High")).not.toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: /^Active$/i }));
    expect(await screen.findByText("High")).toBeInTheDocument();

    qc.clear();
  });

  it("Should suppress duplicate error alert on Single conflict and switch owner when deep-link props change", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/api/profiles")) {
        return jsonResp([
          { id: "default", name: "default" },
          { id: "personal", name: "personal" },
        ]);
      }
      if (url.includes("/api/computers")) {
        return jsonResp({ computers: [] });
      }
      if (url.includes("/api/session-labels/edits") && method === "POST") {
        return jsonResp(
          {
            code: "session_label_conflict",
            error: "1 session has more than one label in this group",
            details: {
              count: "1",
              session_1: "sess-conflict-1",
            },
          },
          409
        );
      }
      if (url.includes("/api/session-labels") && method === "GET") {
        if (url.includes("profile=personal")) {
          return jsonResp({
            revision: "c1",
            groups: [],
            labels: [
              {
                id: "l-personal",
                name: "PersonalOnly",
                name_key: "personalonly",
                color: "#EC4899",
                group_id: null,
                position: 0,
                archived: false,
              },
            ],
          });
        }
        return jsonResp({
          revision: "c1",
          groups: [{ id: "g-area", name: "Area", name_key: "area", mode: "multiple", position: 0 }],
          labels: [
            {
              id: "l-web",
              name: "Web",
              name_key: "web",
              color: "#10B981",
              group_id: "g-area",
              position: 0,
              archived: false,
            },
          ],
        });
      }
      return jsonResp({});
    });

    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText("Web")).toBeInTheDocument();

    // Open Edit group for Area and attempt to switch to Single -> triggers conflict card only (no duplicate alert).
    await user.click(screen.getByRole("button", { name: /Actions for Area/i }));
    await user.click(await screen.findByRole("menuitem", { name: /Edit group/i }));
    await user.click(screen.getByRole("radio", { name: /^Single$/i }));
    await user.click(screen.getByRole("button", { name: /Save changes/i }));

    const conflictCard = await screen.findByTestId("session-label-settings-conflict");
    expect(conflictCard).toBeInTheDocument();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getAllByRole("alert")).toHaveLength(1);

    // Close dialog, then update deep-link initialProfile prop -> switches active owner catalog.
    await user.click(within(dialog).getByRole("button", { name: /^Cancel$/i }));
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="personal" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText("PersonalOnly")).toBeInTheDocument();
    expect(screen.getByLabelText("Profile")).toHaveValue("personal");
    qc.clear();
  });

  it("Should preserve remote owner offline read-only, refresh on reconnect, and hide stale cached labels on permission denial", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    type RemoteState = {
      status: "connected" | "offline" | "needs_attention";
      scopes: string[];
      diagnosis?: { step: string; code: string; message: string; at: string } | null;
    };
    let remoteState: RemoteState = {
      status: "connected",
      scopes: ["sessions:operate", "settings:write"],
      diagnosis: null,
    };
    let remoteLabels = [
      {
        id: "l-remote-1",
        name: "RemoteUrgent",
        name_key: "remoteurgent",
        color: "#EF4444",
        group_id: null,
        position: 0,
        archived: false,
      },
    ];
    let remoteCatalogGets = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default" }]);
      }
      if (url.includes("/api/computers")) {
        return jsonResp({
          computers: [
            {
              id: "comp-remote",
              name: "Build Box",
              platform: "darwin_arm64",
              version: "1.0.0",
              status: remoteState.status,
              enabled: true,
              plan_state: "ok",
              routes: [],
              scopes: remoteState.scopes,
              diagnosis: remoteState.diagnosis ?? null,
              added_at: "2026-01-01T00:00:00Z",
              last_connected_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.includes("/c/comp-remote/api/session-labels") && method === "GET") {
        remoteCatalogGets += 1;
        if (!remoteState.scopes.includes("sessions:operate")) {
          return jsonResp({ code: "forbidden", error: "missing sessions:operate" }, 403);
        }
        return jsonResp({ revision: `r${remoteCatalogGets}`, groups: [], labels: remoteLabels });
      }
      if (url.includes("/api/session-labels") && method === "GET") {
        return jsonResp({
          revision: "local-1",
          groups: [],
          labels: [
            {
              id: "l-local-1",
              name: "LocalOnly",
              name_key: "localonly",
              color: "#3B82F6",
              group_id: null,
              position: 0,
              archived: false,
            },
          ],
        });
      }
      return jsonResp({});
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialComputerId="comp-remote" initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    // Opens directly on the remote owner without flashing local labels.
    expect(screen.getByLabelText("Computer")).toHaveValue("comp-remote");
    expect(await screen.findByText("RemoteUrgent")).toBeInTheDocument();
    expect(screen.queryByText("LocalOnly")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^New label$/i })).toBeEnabled();

    // Remote goes offline: cached remote labels stay visible read-only without switching to local.
    remoteState = { status: "offline", scopes: ["sessions:operate"], diagnosis: null };
    await act(async () => {
      await qc.invalidateQueries({ queryKey: computerRegistryKeys.all });
    });

    expect(
      await screen.findByText(/Build Box is offline\. Showing saved labels as read-only\./i)
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Computer")).toHaveValue("comp-remote");
    expect(screen.getByText("RemoteUrgent")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^New label$/i })).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Actions for RemoteUrgent/i })
    ).not.toBeInTheDocument();

    // Remote reconnects with a newly added label: refreshes immediately and restores edit controls.
    remoteLabels = [
      ...remoteLabels,
      {
        id: "l-remote-2",
        name: "RemoteAfterReconnect",
        name_key: "remoteafterreconnect",
        color: "#10B981",
        group_id: null,
        position: 1,
        archived: false,
      },
    ];
    remoteState = { status: "connected", scopes: ["sessions:operate"], diagnosis: null };
    await act(async () => {
      await qc.invalidateQueries({ queryKey: computerRegistryKeys.all });
    });

    expect(await screen.findByText("RemoteAfterReconnect")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^New label$/i })).toBeEnabled();
    expect(screen.queryByText(/is offline\. Showing saved labels/i)).not.toBeInTheDocument();

    // Phase 1 of permission denial (needs_attention / device_revoked): hides stale cached labels immediately.
    remoteState = {
      status: "needs_attention",
      scopes: [],
      diagnosis: {
        step: "sign_in",
        code: "device_revoked",
        message: "Device access revoked",
        at: "2026-01-01T00:05:00Z",
      },
    };
    await act(async () => {
      await qc.invalidateQueries({ queryKey: computerRegistryKeys.all });
    });

    expect(
      await screen.findByText(/You can’t manage labels for this profile/i)
    ).toBeInTheDocument();
    expect(screen.queryByText("RemoteUrgent")).not.toBeInTheDocument();
    expect(screen.queryByText("RemoteAfterReconnect")).not.toBeInTheDocument();
    expect(screen.queryByText(/is offline\. Showing saved labels/i)).not.toBeInTheDocument();

    // Phase 2 of permission denial (connected without sessions:operate): still hides stale cached labels.
    remoteState = { status: "connected", scopes: ["files:read"], diagnosis: null };
    await act(async () => {
      await qc.invalidateQueries({ queryKey: computerRegistryKeys.all });
    });

    await waitFor(() =>
      expect(screen.getByText(/You can’t manage labels for this profile/i)).toBeInTheDocument()
    );
    expect(screen.queryByText("RemoteUrgent")).not.toBeInTheDocument();
    expect(screen.queryByText("RemoteAfterReconnect")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^New label$/i })).not.toBeInTheDocument();

    qc.clear();
  });

  it("Should list remote profiles when switching to a peer with only 'work' and classify 404 profile_not_found without daemon-update copy (R5)", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    const requestedUrls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      requestedUrls.push(url);
      if (url.includes("/c/comp-work/api/profiles")) {
        return jsonResp([{ id: "p-work", name: "work" }]);
      }
      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "p-default", name: "default" }]);
      }
      if (url.includes("/api/computers")) {
        return jsonResp({
          computers: [
            {
              id: "comp-work",
              name: "Work Peer",
              platform: "darwin_arm64",
              version: "1.0.0",
              status: "connected",
              enabled: true,
              plan_state: "ok",
              routes: [],
              scopes: ["sessions:operate", "settings:write"],
              diagnosis: null,
              added_at: "2026-01-01T00:00:00Z",
              last_connected_at: "2026-01-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.includes("/c/comp-work/api/session-labels")) {
        if (url.includes("profile=work")) {
          return jsonResp({
            revision: "w1",
            groups: [],
            labels: [
              {
                id: "lw-1",
                name: "WorkOnly",
                name_key: "workonly",
                color: "#10B981",
                group_id: null,
                position: 0,
                archived: false,
              },
            ],
          });
        }
        return jsonResp(
          {
            error: {
              code: "profile_not_found",
              message: "profile was not found",
              action: "run compozy profile list",
            },
          },
          404
        );
      }
      if (url.includes("/api/session-labels")) {
        return jsonResp({ revision: "l1", groups: [], labels: [] });
      }
      return jsonResp({});
    });

    // 1. Start on local default, then switch Computer -> Work Peer: resolves peer profile "work" automatically.
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText(/No labels yet/i)).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Computer"), "comp-work");

    expect(await screen.findByText("WorkOnly")).toBeInTheDocument();
    expect(screen.getByLabelText("Profile")).toHaveValue("work");
    expect(screen.queryByText(/Update CompozyOS on this computer/i)).not.toBeInTheDocument();
    expect(
      requestedUrls.some(
        url => url.includes("/c/comp-work/api/session-labels") && url.includes("profile=default")
      )
    ).toBe(false);

    // 2. Explicit deep link to a missing peer profile (404 profile_not_found): shows real error, never daemon-update copy, and still lists "work".
    rerender(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialComputerId="comp-work" initialProfile="missing" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText(/Couldn’t load labels/i)).toBeInTheDocument();
    expect(screen.getByText(/profile was not found/i)).toBeInTheDocument();
    expect(screen.queryByText(/Update CompozyOS on this computer/i)).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Profile"), "work");
    expect(await screen.findByText("WorkOnly")).toBeInTheDocument();

    qc.clear();
  });

  it("Should guard reorder/archive/drop when stale and surface partial-failure recovery on cross-group drop (R7)", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    let catalogGets = 0;
    const edits: Array<Record<string, unknown>> = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/api/profiles")) return jsonResp([{ id: "default", name: "default" }]);
      if (url.includes("/api/computers")) return jsonResp({ computers: [] });
      if (url.includes("/api/session-labels/edits") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        edits.push(body);
        if (body.op === "update_label") {
          return jsonResp({
            revision: "c2",
            label: {
              id: "l-move",
              name: "MoveMe",
              name_key: "moveme",
              color: "#3B82F6",
              group_id: "g-target",
              position: 0,
              archived: false,
            },
          });
        }
        if (body.op === "order_labels") {
          return jsonResp({ code: "session_label_stale", error: "Catalog changed" }, 409);
        }
      }
      if (url.includes("/api/session-labels") && method === "GET") {
        catalogGets += 1;
        return jsonResp({
          revision: catalogGets === 1 ? "c1" : "c2",
          groups: [
            { id: "g-target", name: "Target", name_key: "target", mode: "multiple", position: 0 },
          ],
          labels: [
            {
              id: "l-move",
              name: "MoveMe",
              name_key: "moveme",
              color: "#3B82F6",
              group_id: catalogGets === 1 ? null : "g-target",
              position: 0,
              archived: false,
            },
          ],
        });
      }
      return jsonResp({});
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText("MoveMe")).toBeInTheDocument();
    const row = screen.getByTestId("session-label-settings-row-l-move");
    const targetSection = screen.getByTestId("session-label-settings-section-g-target");
    const { fireEvent } = await import("@testing-library/react");
    fireEvent.dragStart(row, { dataTransfer: { effectAllowed: "", setData: vi.fn() } });
    fireEvent.dragOver(targetSection);
    fireEvent.drop(targetSection);

    // Cross-group move succeeded (update_label) then order_labels hit 409 -> refetches owner catalog and enters stale state.
    expect(
      await screen.findByText(/Labels changed in another window\. Reload before editing\./i)
    ).toBeInTheDocument();
    await waitFor(() => expect(catalogGets).toBeGreaterThanOrEqual(2));
    expect(edits.map(e => e.op)).toEqual(["update_label", "order_labels"]);

    // While stale, another drop is blocked by the stale guard (zero additional edit POSTs).
    fireEvent.dragStart(screen.getByTestId("session-label-settings-row-l-move"), {
      dataTransfer: { effectAllowed: "", setData: vi.fn() },
    });
    fireEvent.dragOver(targetSection);
    fireEvent.drop(targetSection);
    expect(edits).toHaveLength(2);

    qc.clear();
  });

  it("Should recover from first-page archived 503 via Retry and keep Load more accessible while searching across 51 archived labels", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const page1Archived = Array.from({ length: 50 }, (_, index) => ({
      id: `arch-${index + 1}`,
      name: `Archived ${String(index + 1).padStart(2, "0")}`,
      name_key: `archived ${String(index + 1).padStart(2, "0")}`,
      color: "#64748B",
      group_id: null,
      position: index,
      archived: true,
    }));
    const page2Archived = [
      {
        id: "arch-51",
        name: "PageTwoOnly",
        name_key: "pagetwoonly",
        color: "#64748B",
        group_id: null,
        position: 50,
        archived: true,
      },
    ];
    let firstArchivedAttempts = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) return jsonResp([{ id: "default", name: "default" }]);
      if (url.includes("/api/computers")) return jsonResp({ computers: [] });
      if (url.includes("/api/session-labels") && url.includes("archived=true")) {
        if (url.includes("cursor=cur-arch-2")) {
          return jsonResp({
            revision: "c5",
            groups: [],
            labels: page2Archived,
            page: { limit: 50, has_more: false },
          });
        }
        firstArchivedAttempts += 1;
        if (firstArchivedAttempts === 1) {
          return jsonResp({ error: { message: "archived store busy" } }, 503);
        }
        return jsonResp({
          revision: "c5",
          groups: [],
          labels: page1Archived,
          page: { limit: 50, has_more: true, next_cursor: "cur-arch-2" },
        });
      }
      if (url.includes("/api/session-labels")) {
        return jsonResp({ revision: "c5", groups: [], labels: [] });
      }
      return jsonResp({});
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText(/No labels yet/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Archived" }));

    // First-page 503 surfaces recoverable Retry and NEVER shows "No archived labels".
    expect(await screen.findByText(/Couldn’t load archived labels/i)).toBeInTheDocument();
    expect(screen.queryByText(/No archived labels/i)).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Archived 01")).toBeInTheDocument();

    // Searching for item #51 (on page 2) keeps Load more accessible without claiming "No matching labels".
    const searchInput = screen.getByLabelText("Search labels");
    await user.type(searchInput, "PageTwoOnly");
    expect(await screen.findByText(/No matches in loaded archived labels/i)).toBeInTheDocument();
    expect(screen.queryByText(/^No matching labels$/i)).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Load more archived labels/i }));
    expect(await screen.findByText("PageTwoOnly")).toBeInTheDocument();

    // Once all pages are loaded, a truly absent search term confirms "No matching labels".
    await user.clear(searchInput);
    await user.type(searchInput, "TrulyAbsentName");
    expect(await screen.findByText(/No matching labels/i)).toBeInTheDocument();

    qc.clear();
  });

  it("Should immediately hide cached archived labels and Restore actions when page 2 returns 403 forbidden", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) return jsonResp([{ id: "default", name: "default" }]);
      if (url.includes("/api/computers")) return jsonResp({ computers: [] });
      if (url.includes("/api/session-labels") && url.includes("archived=true")) {
        if (url.includes("cursor=cur-revoked")) {
          return jsonResp(
            { error: { code: "session_label_forbidden", message: "Access revoked" } },
            403
          );
        }
        return jsonResp({
          revision: "c5",
          groups: [],
          labels: [
            {
              id: "arch-legacy",
              name: "LegacySecret",
              name_key: "legacysecret",
              color: "#64748B",
              group_id: null,
              position: 0,
              archived: true,
            },
          ],
          page: { limit: 50, has_more: true, next_cursor: "cur-revoked" },
        });
      }
      if (url.includes("/api/session-labels")) {
        return jsonResp({ revision: "c5", groups: [], labels: [] });
      }
      return jsonResp({});
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelSettings initialProfile="default" />
        </UIProvider>
      </QueryClientProvider>
    );

    expect(await screen.findByText(/No labels yet/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Archived" }));
    expect(await screen.findByText("LegacySecret")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Restore/i })).toBeInTheDocument();

    // Page 2 returns 403 after permission revocation -> immediately hides cached rows, Restore, and Retry!
    await user.click(screen.getByRole("button", { name: /Load more archived labels/i }));
    expect(
      await screen.findByText(/You can’t manage labels for this profile/i)
    ).toBeInTheDocument();
    expect(screen.queryByText("LegacySecret")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Restore/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Retry/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New label/i })).not.toBeInTheDocument();

    qc.clear();
  });
});
