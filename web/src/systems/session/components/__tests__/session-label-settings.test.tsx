// Suite: Real Settings → Labels manager lifecycle (UT-004)
// Invariant: Settings → Labels works with zero sessions, reorders via keyboard (Move down/up),
//            reports stale 409 conflicts inline until explicit Reload, and recovers archived labels
//            via the Archived view without any generic config save or restart.
// Owning layer: component (systems/session/components/session-labels)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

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

    // Keyboard reorder: Move Urgent down -> sends immediate order_labels edit.
    await user.click(screen.getByRole("button", { name: /Actions for Urgent/i }));
    await user.click(await screen.findByRole("menuitem", { name: /Move down/i }));
    await waitFor(() => expect(editOps.some(op => op.op === "order_labels")).toBe(true));
    expect(editOps.find(op => op.op === "order_labels")).toMatchObject({
      op: "order_labels",
      group_id: "g-prio",
      label_ids: ["l-high", "l-urgent"],
    });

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
});
