import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AgentInstancePayload } from "@/systems/agent";

import { useSessionCreator } from "../../hooks/use-session-creator";
import { alwaysOnThreadOwner } from "../always-on-owner";

const mockInstances = vi.hoisted(() => vi.fn(async () => [] as AgentInstancePayload[]));

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({ instances: await mockInstances(), capacity: {} }),
}));

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

describe("useSessionCreator", () => {
  it("Should name the instance whose main session spawned a session", async () => {
    mockInstances.mockResolvedValue([agentInstanceFixture()]);
    const lineage = { parent_session_id: "sess-main-triage" } as never;
    const { result } = renderHook(() => useSessionCreator({ id: "sess-child", lineage }), {
      wrapper,
    });

    await waitFor(() => expect(result.current?.agent_name).toBe("triage"));
  });

  it("Should find no creator for the main session itself", async () => {
    mockInstances.mockResolvedValue([agentInstanceFixture()]);
    const { result } = renderHook(
      () => useSessionCreator({ id: "sess-main-triage", lineage: undefined }),
      { wrapper }
    );

    await waitFor(() => expect(mockInstances).toHaveBeenCalled());
    expect(result.current).toBeUndefined();
  });
});

describe("alwaysOnThreadOwner", () => {
  const triage = agentInstanceFixture();
  const review = agentInstanceFixture({ id: "ainst-review", main_session_id: "sess-main-review" });
  type Lineage = { kind: string; parent_session_id: string; root_session_id: string };
  const lineage = (parent: string, root: string, kind = "spawn"): Lineage => ({
    kind,
    parent_session_id: parent,
    root_session_id: root,
  });
  /** Walks `id` over a lineage table, as the open session's ancestors load. */
  const ownerOf = (
    instances: AgentInstancePayload[],
    id: string,
    table: Record<string, Lineage | undefined>
  ) =>
    alwaysOnThreadOwner(
      instances,
      { id, lineage: table[id] as never },
      async ancestor => table[ancestor] as never
    );

  it("Should own a main session, its side chat, and a child below it by its parent chain", async () => {
    const table = {
      "sess-side": lineage("sess-main-triage", "sess-main-triage", "side"),
      "sess-grandchild": lineage("sess-side", "sess-main-triage"),
    };
    expect(await ownerOf([triage, review], "sess-main-triage", table)).toBe(triage);
    expect(await ownerOf([triage, review], "sess-side", table)).toBe(triage);
    expect(await ownerOf([triage, review], "sess-grandchild", table)).toBe(triage);
  });

  it("Should prefer the session's own agent over the one that spawned it", async () => {
    const table = { "sess-main-review": lineage("sess-main-triage", "sess-main-triage") };
    expect(await ownerOf([triage, review], "sess-main-review", table)).toBe(review);
  });

  it("Should leave a fork or continuation of a main to itself, unless it is the main", async () => {
    for (const kind of ["fork", "continue"]) {
      const table = { "sess-copy": lineage("sess-main-triage", "sess-main-triage", kind) };
      expect(await ownerOf([triage], "sess-copy", table)).toBeUndefined();
      expect(
        (await ownerOf([{ ...triage, main_session_id: "sess-copy" }], "sess-copy", table))?.id
      ).toBe(triage.id);
    }
  });

  it("Should keep a continuation of a thread member inside the thread", async () => {
    const table = {
      "sess-child": lineage("sess-main-triage", "sess-main-triage"),
      "sess-child-next": lineage("sess-child", "sess-main-triage", "continue"),
    };
    expect(await ownerOf([triage], "sess-child-next", table)).toBe(triage);
  });

  it("Should find no owner for a child of an operator fork of a main, whose root is the main [BUG-2]", async () => {
    const table = {
      "sess-fork": lineage("sess-main-triage", "sess-main-triage", "fork"),
      "sess-fork-child": lineage("sess-fork", "sess-main-triage"),
      "sess-real-child": lineage("sess-main-triage", "sess-main-triage"),
    };
    expect(await ownerOf([triage], "sess-fork-child", table)).toBeUndefined();
    expect(await ownerOf([triage], "sess-fork", table)).toBeUndefined();
    expect(await ownerOf([triage], "sess-real-child", table)).toBe(triage);
  });

  it("Should find no owner for an ordinary session, a missing ancestor, or a lineage cycle", async () => {
    const table = {
      "sess-x": lineage("sess-y", "sess-y"),
      "sess-orphan": lineage("sess-gone", "sess-main-triage"),
      "sess-a": lineage("sess-b", "sess-main-triage"),
      "sess-b": lineage("sess-a", "sess-main-triage"),
    };
    expect(await ownerOf([triage], "sess-x", table)).toBeUndefined();
    expect(await ownerOf([triage], "sess-orphan", table)).toBeUndefined();
    expect(await ownerOf([triage], "sess-a", table)).toBeUndefined();
  });
});
