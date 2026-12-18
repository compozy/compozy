import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AgentInstancePayload } from "@/systems/agent";

import { useSessionCreator } from "../../hooks/use-session-creator";
import { alwaysOnOwnerOf } from "../always-on-owner";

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

describe("alwaysOnOwnerOf", () => {
  const triage = agentInstanceFixture();
  const review = agentInstanceFixture({ id: "ainst-review", main_session_id: "sess-main-review" });
  const lineage = (parent: string, root: string) =>
    ({ parent_session_id: parent, root_session_id: root }) as never;

  it("Should own a main session, its side chat, and a child below it by lineage", () => {
    expect(alwaysOnOwnerOf([triage, review], { id: "sess-main-triage", lineage: undefined })).toBe(
      triage
    );
    expect(
      alwaysOnOwnerOf([triage, review], {
        id: "sess-side",
        lineage: lineage("sess-main-triage", "sess-main-triage"),
      })
    ).toBe(triage);
    expect(
      alwaysOnOwnerOf([triage, review], {
        id: "sess-grandchild",
        lineage: lineage("sess-side", "sess-main-review"),
      })
    ).toBe(review);
  });

  it("Should prefer the session's own agent over the one that spawned it", () => {
    expect(
      alwaysOnOwnerOf([triage, review], {
        id: "sess-main-review",
        lineage: lineage("sess-main-triage", "sess-main-triage"),
      })
    ).toBe(review);
  });

  it("Should leave a fork or continuation of a main to itself, unless it is the main", () => {
    for (const kind of ["fork", "continue"]) {
      const source = {
        kind,
        parent_session_id: "sess-main-triage",
        root_session_id: "sess-main-triage",
      };
      expect(
        alwaysOnOwnerOf([triage], { id: "sess-copy", lineage: source as never })
      ).toBeUndefined();
      expect(
        alwaysOnOwnerOf([{ ...triage, main_session_id: "sess-copy" }], {
          id: "sess-copy",
          lineage: source as never,
        })?.id
      ).toBe(triage.id);
    }
  });

  it("Should not find a grandchild whose root moved with a reparent of the main", () => {
    expect(
      alwaysOnOwnerOf([triage], {
        id: "sess-grandchild",
        lineage: lineage("sess-side", "sess-new-root"),
      })
    ).toBeUndefined();
  });

  it("Should find no owner for an ordinary session", () => {
    expect(
      alwaysOnOwnerOf([triage], { id: "sess-x", lineage: lineage("sess-y", "sess-y") })
    ).toBeUndefined();
  });
});
