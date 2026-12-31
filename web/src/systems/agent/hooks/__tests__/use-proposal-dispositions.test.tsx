// Invariant: operator proposal dispositions (dismiss, snooze, unsnooze) route to the owning
// computer, invalidate instance + session catalog reads on settle, and translate every backend
// error code into clear copy.
import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { computerQueryKey, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { AgentInstanceApiError } from "../../adapters/agent-instance-error";
import { agentKeys } from "../../lib/query-keys";
import { proposalDispositionFailure, useProposalDispositions } from "../use-proposal-dispositions";

const actionsMock = vi.hoisted(() => ({
  dismiss: vi.fn(),
  snooze: vi.fn(),
  unsnooze: vi.fn(),
}));

vi.mock("../../adapters/agent-instance-actions-api", () => ({
  dismissAgentInstanceProposal: actionsMock.dismiss,
  snoozeAgentInstanceProposal: actionsMock.snooze,
  unsnoozeAgentInstanceProposal: actionsMock.unsnooze,
}));

const INSTANCE = { id: "ainst-1", profile_name: "default" };

describe("useProposalDispositions", () => {
  beforeEach(() => {
    actionsMock.dismiss.mockReset().mockResolvedValue({ disposition: { state: "dismissed" } });
    actionsMock.snooze.mockReset().mockResolvedValue({ disposition: { state: "snoozed" } });
    actionsMock.unsnooze.mockReset().mockResolvedValue({ cleared: true });
  });

  it("Should map backend proposal disposition error codes to plain copy", () => {
    expect(
      proposalDispositionFailure(
        new AgentInstanceApiError("picked", 409, "proposal_already_picked")
      )
    ).toEqual({ code: "proposal_already_picked", words: "This was already picked." });
    expect(
      proposalDispositionFailure(
        new AgentInstanceApiError("dismissed", 409, "proposal_already_dismissed")
      )
    ).toEqual({ code: "proposal_already_dismissed", words: "This was already dismissed." });
    expect(
      proposalDispositionFailure(
        new AgentInstanceApiError("untracked", 422, "report_not_disposition_tracked")
      )
    ).toEqual({
      code: "report_not_disposition_tracked",
      words: "Older proposals can't be snoozed or dismissed.",
    });
    expect(
      proposalDispositionFailure(new AgentInstanceApiError("untracked", 422, "proposal_untracked"))
    ).toEqual({
      code: "proposal_untracked",
      words: "Older proposals can't be snoozed or dismissed.",
    });
    expect(
      proposalDispositionFailure(new AgentInstanceApiError("missing", 404, "report_not_found"))
    ).toEqual({ code: "report_not_found", words: "This report is no longer kept." });
    expect(
      proposalDispositionFailure(new AgentInstanceApiError("bad", 422, "invalid_snooze_time"))
    ).toEqual({
      code: "invalid_snooze_time",
      words: "Choose a future time within the next 90 days.",
    });
    expect(
      proposalDispositionFailure(new AgentInstanceApiError("bad", 422, "invalid_snooze_until"))
    ).toEqual({
      code: "invalid_snooze_until",
      words: "Choose a future time within the next 90 days.",
    });
    expect(
      proposalDispositionFailure(
        new AgentInstanceApiError("forbidden", 403, "proposal_disposition_operator_only")
      )
    ).toEqual({
      code: "proposal_disposition_operator_only",
      words: "Only you can dismiss or snooze proposals.",
    });
    expect(proposalDispositionFailure(new Error("network"))).toEqual({
      code: "",
      words: "Couldn't update this proposal. Try again.",
    });
  });

  it("Should wait for the reports and not for the slow session lists", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let answerReports: () => void = () => undefined;
    const reports = vi
      .fn<() => Promise<string>>()
      .mockResolvedValueOnce("old")
      .mockImplementation(
        () =>
          new Promise(resolve => {
            answerReports = () => resolve("new");
          })
      );
    const reportsKey = agentKeys.instanceProjectedReports(INSTANCE.id);
    for (const options of [
      { queryKey: reportsKey, queryFn: reports },
      {
        queryKey: [...computerQueryKey(LOCAL_COMPUTER_ID, "sessions", "list"), "ws-1"],
        queryFn: () => new Promise<string>(() => undefined),
      },
    ]) {
      onTestFinished(new QueryObserver<string>(client, options).subscribe(() => undefined));
    }
    await waitFor(() => expect(client.getQueryData(reportsKey)).toBe("old"));
    const { result } = renderHook(() => useProposalDispositions(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });

    act(() =>
      result.current.dismiss.mutate({
        computerId: LOCAL_COMPUTER_ID,
        instance: INSTANCE,
        reportId: "rpt-1",
        proposal: 0,
      })
    );
    await waitFor(() => expect(reports).toHaveBeenCalledTimes(2));
    expect(result.current.dismiss.isPending).toBe(true);
    await act(async () => answerReports());
    await waitFor(() => expect(result.current.dismiss.isPending).toBe(false));
    expect(client.getQueryData(reportsKey)).toBe("new");
  });

  it("Should dismiss, snooze, and unsnooze and invalidate instance + session catalog caches", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const reportsKey = agentKeys.instanceProjectedReports(INSTANCE.id);
    const instancesKey = agentKeys.instanceList("default", ["default"]);
    const sessionsListKey = [...computerQueryKey(LOCAL_COMPUTER_ID, "sessions", "list"), "ws-1"];
    client.setQueryData(reportsKey, []);
    client.setQueryData(instancesKey, { instances: [], capacity: {} });
    client.setQueryData(sessionsListKey, []);

    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );

    const { result } = renderHook(() => useProposalDispositions(), { wrapper });

    await act(async () => {
      await result.current.snooze.mutateAsync({
        computerId: LOCAL_COMPUTER_ID,
        instance: INSTANCE,
        reportId: "rpt-1",
        proposal: 0,
        until: "2026-12-19T12:00:00Z",
      });
    });
    expect(actionsMock.snooze).toHaveBeenCalledExactlyOnceWith(
      INSTANCE,
      "rpt-1",
      0,
      "2026-12-19T12:00:00Z"
    );
    await waitFor(() => {
      expect(client.getQueryState(reportsKey)?.isInvalidated).toBe(true);
      expect(client.getQueryState(instancesKey)?.isInvalidated).toBe(true);
      expect(client.getQueryState(sessionsListKey)?.isInvalidated).toBe(true);
    });

    await act(async () => {
      await result.current.unsnooze.mutateAsync({
        computerId: "cmp_remote_1",
        instance: INSTANCE,
        reportId: "rpt-1",
        proposal: 0,
      });
    });
    expect(actionsMock.unsnooze).toHaveBeenCalledExactlyOnceWith(
      INSTANCE,
      "rpt-1",
      0,
      "cmp_remote_1"
    );

    await act(async () => {
      await result.current.dismiss.mutateAsync({
        computerId: LOCAL_COMPUTER_ID,
        instance: INSTANCE,
        reportId: "rpt-1",
        proposal: 1,
      });
    });
    expect(actionsMock.dismiss).toHaveBeenCalledExactlyOnceWith(INSTANCE, "rpt-1", 1);
  });
});
