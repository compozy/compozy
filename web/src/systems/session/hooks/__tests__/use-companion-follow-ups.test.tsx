import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { TooltipProvider, UIProvider } from "@compozy/ui";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";
import { CompanionFollowUpsSection } from "../../components/always-on/companion/always-on-companion-follow-ups";
import type { FollowUpItem } from "../../lib/companion-follow-ups";
import { companionFollowUpsFixture, companionWaitsFixture } from "../../mocks/companion-follow-ups";
import { useCompanionFollowUps } from "../use-companion-follow-ups";

const navigate = vi.hoisted(() => vi.fn());
vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => navigate,
}));

const target = { id: "ainst-1", profile_name: "work", follow_ups_enabled: true };
const scope = {
  instance: agentInstanceFixture(target),
  computerId: "cmp_studio",
  readOnly: false,
  archived: false,
};
const path = "/c/cmp_studio/api/agent-instances/ainst-1";
const followUps = path + "/follow-ups";
const due = companionFollowUpsFixture.due.map(item => ({
  ...item,
  due_at: "2000-01-01T00:00:00Z",
}));
const done = { type: "update", id: "overdue", body: { state: "done" } } as const;

function setup(overrides: Partial<typeof scope> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return renderHook(() => useCompanionFollowUps({ ...scope, ...overrides }), { wrapper });
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("Companion follow-up sync", () => {
  it("Should route a source turn through the session permalink", async () => {
    mockJsonResponse({ follow_ups: due });
    const { result } = setup();
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    result.current.onOpenMessage?.("session-1", { turn: "turn-1", computer: scope.computerId });
    expect(navigate).toHaveBeenCalledWith({
      to: "/session/$id",
      params: { id: "session-1" },
      search: { turn: "turn-1", computer: scope.computerId },
    });
  });

  it("Should write once on the selected computer and refresh the same profile", async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(Response.json({ follow_ups: due }))
      .mockResolvedValueOnce(Response.json({ follow_up: { state: "done" } }));
    mockJsonResponse({ follow_ups: [] });
    const { result } = setup();
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    await act(async () => {
      const first = result.current.onAction(done);
      expect(await result.current.onAction(done)).toBe(false);
      expect(await first).toBe(true);
    });
    await waitFor(() => expect(result.current.pendingCount).toBe(0));
    await expectFetchRequest({ path: followUps + "?profile=work" });
    await expectFetchRequest({
      callIndex: 1,
      path: followUps + "/overdue?profile=work",
      method: "PATCH",
      body: done.body,
    });
    await expectFetchRequest({ callIndex: 2, path: followUps + "?profile=work" });
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  it("Should re-read the winning state after a conflict", async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(Response.json({ follow_ups: due }))
      .mockResolvedValueOnce(Response.json({ error: "Conflict" }, { status: 409 }));
    mockJsonResponse({ follow_ups: [] });
    const { result } = setup();
    await waitFor(() => expect(result.current.pendingCount).toBe(1));
    await act(async () => {
      expect(await result.current.onAction(done)).toBe(false);
    });
    await waitFor(() => expect(result.current.saveFailure).toBe("failed"));
    expect(result.current.pendingCount).toBe(0);
  });

  it.each([{ readOnly: true }, { archived: true }])(
    "Should block writes for %o",
    async overrides => {
      mockJsonResponse({ follow_ups: [] });
      const { result } = setup(overrides);
      await waitFor(() => expect(result.current.loading).toBe(false));
      expect(await result.current.onAction({ type: "toggle", enabled: false })).toBe(false);
      expect(await result.current.onAction(done)).toBe(false);
      expect(fetch).toHaveBeenCalledTimes(1);
    }
  );
});

describe("Companion follow-up dialog on a live list [UT-031]", () => {
  const wait: FollowUpItem = {
    ...companionWaitsFixture.acknowledged,
    due_at: "2999-12-30T20:00:00Z",
  };
  /** A computer from before the answer rules does not send this field. */
  const older = { ...wait, expects: undefined } as unknown as FollowUpItem;
  let rows: FollowUpItem[];
  let writes: { method: string; path: string; body: Record<string, unknown> }[];
  let answer: () => Promise<Response>;

  beforeEach(() => {
    rows = [wait];
    writes = [];
    answer = async () => Response.json({ follow_up: rows[0] });
    vi.mocked(fetch).mockImplementation(async input => {
      const request = input as Request;
      if (request.method === "GET") return Response.json({ follow_ups: rows });
      const body = (await request.clone().json()) as Record<string, unknown>;
      writes.push({ method: request.method, path: new URL(request.url).pathname, body });
      return answer();
    });
  });

  function Live() {
    const followUps = useCompanionFollowUps(scope);
    return <CompanionFollowUpsSection followUps={followUps} readOnly={followUps.readOnly} />;
  }

  async function open(name: "Change" | "Add") {
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <UIProvider reducedMotion="never" skipAnimations>
          <TooltipProvider>
            <Live />
          </TooltipProvider>
        </UIProvider>
      </QueryClientProvider>
    );
    const options = await screen.findByRole("button", { name: /Options for Purchase order/ });
    await user.click(
      name === "Change" ? options : screen.getByRole("button", { name: "Follow-up options" })
    );
    await user.click(await screen.findByRole("menuitem", { name }));
    const dialog = within(await screen.findByRole("dialog"));
    return { client, dialog, user };
  }

  async function fillApproval(
    { dialog, user }: Pick<Awaited<ReturnType<typeof open>>, "dialog" | "user">,
    title = "Budget"
  ) {
    await user.type(dialog.getByRole("textbox", { name: "Title" }), title);
    await user.click(dialog.getByRole("button", { name: "Approval" }));
    await user.type(dialog.getByRole("textbox", { name: "Person" }), "Ana");
    await user.type(dialog.getByRole("textbox", { name: "Subject" }), "Budget 2027");
  }

  const closed = () => waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  const chosen = (name: string) =>
    waitFor(() =>
      expect(screen.getByRole("button", { name })).toHaveAttribute("aria-pressed", "true")
    );

  it("Should save only the deadline when the expected answer changed in another window", async () => {
    const { client, dialog, user } = await open("Change");
    await user.click(dialog.getByRole("switch", { name: "Date without a time" }));
    rows = [{ ...wait, expects: "item" }];
    await act(() => client.invalidateQueries());
    await chosen("File");
    await user.click(dialog.getByRole("button", { name: "Save" }));
    await closed();
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({
      method: "PATCH",
      path: followUps + "/order",
      body: { due_date_only: true },
    });
    expect(writes[0]!.body).not.toHaveProperty("expects");
  });

  it.each([
    ["before the save", true],
    ["at the save", false],
  ])("Should show a new expected answer and ask again when it arrives %s", async (_, refreshes) => {
    const { client, dialog, user } = await open("Change");
    await user.click(dialog.getByRole("button", { name: "Reply" }));
    rows = [{ ...wait, expects: "item" }];
    if (refreshes) await act(() => client.invalidateQueries());
    else await user.click(dialog.getByRole("button", { name: "Save" }));
    await chosen("File");
    expect(dialog.getByText(/^This changed in another place/)).toBeVisible();
    expect(dialog.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(writes).toEqual([]);
    await user.click(dialog.getByRole("button", { name: "Reply" }));
    answer = async () => Response.json({ follow_up: { ...wait, expects: "reply" } });
    await user.click(dialog.getByRole("button", { name: "Save" }));
    await closed();
    expect(writes.map(write => write.body)).toEqual([{ expects: "reply" }]);
  });

  it("Should keep the request key of each content until its own Add succeeds", async () => {
    const view = await open("Add");
    const { dialog, user } = view;
    await fillApproval(view);
    const saved = { follow_up: { ...wait, id: "budget" } };
    answer = async () => {
      throw new TypeError("The connection closed");
    };
    await user.click(dialog.getByRole("button", { name: "Add" }));
    expect(
      await dialog.findByText(/Add it again without changes\. I will not create a second one\.$/)
    ).toBeVisible();
    const title = dialog.getByRole("textbox", { name: "Title" });
    await user.type(title, "s");
    await user.click(dialog.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(writes).toHaveLength(2));
    await waitFor(() => expect(dialog.getByRole("button", { name: "Add" })).toBeEnabled());
    await user.type(title, "{Backspace}");
    answer = async () => Response.json(saved, { status: 201 });
    await user.click(dialog.getByRole("button", { name: "Add" }));
    await closed();

    for (const again of ["Budgets", "Budget"]) {
      await user.click(screen.getByRole("button", { name: "Follow-up options" }));
      await user.click(await screen.findByRole("menuitem", { name: "Add" }));
      const next = within(await screen.findByRole("dialog"));
      await fillApproval({ user, dialog: next }, again);
      await user.click(next.getByRole("button", { name: "Add" }));
      await closed();
    }
    const keys = writes.map(write => write.body.request_id);
    expect(keys).toEqual(keys.map(() => expect.stringMatching(/./)));
    const [budget, budgets, , , later] = keys;
    expect(keys).toEqual([budget, budgets, budget, budgets, later]);
    expect(new Set(keys).size).toBe(3);
  });

  it("Should repeat the key of a lost Add after a refusal of the next attempt", async () => {
    const view = await open("Add");
    const { dialog, user } = view;
    await fillApproval(view, "Travel plan");
    const add = dialog.getByRole("button", { name: "Add" });
    const uncertain = /^I do not know if this was saved\./;
    answer = async () => {
      throw new TypeError("The connection closed");
    };
    await user.click(add);
    expect(await dialog.findByText(uncertain)).toBeVisible();
    for (const status of [429, 409]) {
      const count = writes.length;
      let refuse!: (response: Response) => void;
      const refusal = new Promise<Response>(resolve => {
        refuse = resolve;
      });
      answer = () => refusal;
      await user.click(add);
      await waitFor(() => expect(writes).toHaveLength(count + 1));
      await waitFor(() => expect(add).toBeDisabled());
      refuse(Response.json({ error: "Refused", code: "refused" }, { status }));
      await waitFor(() => expect(add).toBeEnabled());
      expect(await dialog.findByText(uncertain)).toBeVisible();
    }
    answer = async () => Response.json({ follow_up: { ...wait, id: "travel" } }, { status: 201 });
    await user.click(add);
    await closed();
    expect(writes).toHaveLength(4);
    expect(new Set(writes.map(write => write.body.request_id)).size).toBe(1);
    expect(writes[0]!.body.request_id).toEqual(expect.stringMatching(/./));
  });

  it("Should ask for an update of an older computer and still save a deadline there", async () => {
    rows = [older];
    const { dialog, user } = await open("Change");
    expect(dialog.getByText(/update CompozyOS on the remote computer\.$/)).toBeVisible();
    expect(dialog.queryByRole("button", { name: "Approval" })).not.toBeInTheDocument();
    await user.click(dialog.getByRole("switch", { name: "Date without a time" }));
    await user.click(dialog.getByRole("button", { name: "Save" }));
    await closed();
    expect(writes).toHaveLength(1);
    expect(writes[0]!.body).not.toHaveProperty("expects");
  });

  it("Should offer no approval or file for a new item of an older computer", async () => {
    rows = [older];
    const { dialog } = await open("Add");
    expect(dialog.getByText(/update CompozyOS on the remote computer\.$/)).toBeVisible();
    expect(dialog.getByRole("button", { name: "Reply" })).toBeVisible();
    expect(dialog.queryByRole("button", { name: "Approval" })).not.toBeInTheDocument();
    expect(dialog.queryByRole("button", { name: "File" })).not.toBeInTheDocument();
  });

  it("Should stay open when the answer does not keep the approval", async () => {
    const view = await open("Add");
    await fillApproval(view);
    answer = async () => Response.json({ follow_up: older }, { status: 201 });
    await view.user.click(view.dialog.getByRole("button", { name: "Add" }));
    expect(
      await view.dialog.findByText(/^The remote computer did not save the answer/)
    ).toBeVisible();
    expect(view.dialog.getByRole("button", { name: "Add" })).toBeDisabled();
    expect(writes).toHaveLength(1);
  });
});
