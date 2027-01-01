import { computerHeldActions } from "../needs-you/held-actions";
import { needsYouItemKey } from "@compozy/client-core";

import { ComputerApiError } from "@/data/api-error";
import { createComputerCalls } from "@/data/computer-calls";
import { fixturePermission, fixtureQuestion, fixtureStudioSessions } from "@/data/fixture-sessions";
import { fixturePermissionTranscript } from "@/data/fixture-transcripts";
import { fixtureComputersByStatus } from "@/data/fixtures";
import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type {
  SessionListChange,
  SessionRef,
  StreamHandlers,
  TranscriptPageData,
} from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import {
  REPORT_GAP_MS,
  WATCH_FALLBACK_MS,
  createComputerNeedsYouApi,
  type ComputerNeedsYouDeps,
} from "../needs-you/computer-needs-you";

const { online, offline, connecting, notAllowed } = fixtureComputersByStatus;
const waiting = fixtureStudioSessions.filter(session => session.pending_interactions.length > 0);
const TARGET = {
  computerId: online.computer.id,
  workspaceId: "ws/platform",
  sessionId: "ses_ledger_v2",
  requestId: fixtureQuestion.provider_request_id,
};

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function setup(snapshots: ComputerSnapshot[] = [online]) {
  const streams: { id: string; handlers: StreamHandlers<SessionListChange>; close: jest.Mock }[] =
    [];
  const list = jest.fn(async (_id: string, _options?: object) => ({
    sessions: waiting,
    nextCursor: null as string | null,
  }));
  const transcript = jest.fn(
    async (_ref: SessionRef) =>
      ({ entries: fixturePermissionTranscript }) as unknown as TranscriptPageData
  );
  const respond = jest.fn(async (_path: string, _init?: RequestInit) => json({}));
  const deps: ComputerNeedsYouDeps = {
    computers: { list: async () => snapshots, onChange: () => () => undefined },
    sessions: {
      list,
      transcript,
      get: async () => waiting[1]!,
      watchList: (id, handlers) => {
        const close = jest.fn();
        streams.push({ id, handlers, close });
        return { close };
      },
    },
    calls: createComputerCalls(() => respond as unknown as typeof fetch),
    account: {
      devices: async () => [
        {
          id: "dev_mac",
          name: "Maya's MacBook",
          kind: "desktop",
          lastSeenAt: "",
          thisDevice: false,
          platform: null,
          model: null,
        },
      ],
    },
  };
  return { deps, api: createComputerNeedsYouApi(deps), list, transcript, respond, streams };
}

describe("createComputerNeedsYouApi", () => {
  it("Should keep a previous approval and its final status when a link opens", async () => {
    const { deps, respond } = setup();
    const approval = {
      approval_id: "apr_mail",
      session_id: TARGET.sessionId,
      approval_status: "approved",
      decided_by: "human",
      requested_at: "2026-12-28T13:00:00Z",
    };
    respond.mockImplementation(async () => json(approval));
    const api = createComputerNeedsYouApi({ ...deps, held: computerHeldActions(deps.calls) });
    await expect(api.read({ ...TARGET, requestId: approval.approval_id })).resolves.toMatchObject({
      held: { approval },
      read: { status: "approved", resolved_by: "human" },
    });
  });

  it("Should name the session of a held action in All projects, which has no workspace ID", async () => {
    const { deps, respond } = setup();
    const approval = {
      approval_id: "apr_mail",
      session_id: "ses_always_on",
      approval_status: "pending",
      origin: "hosted_tool",
      requested_at: "2026-12-28T13:00:00Z",
    };
    respond.mockImplementation(async path =>
      json(path.includes("/operations") ? { operations: [] } : { approvals: [approval] })
    );
    const api = createComputerNeedsYouApi({ ...deps, held: computerHeldActions(deps.calls) });
    const [studio] = await api.list();
    expect(studio?.sessions?.get("ses_always_on")?.workspace_id).toBe(ALL_PROJECTS_ID);
  });

  it("Should open a linked operation only for its original session", async () => {
    const { deps, respond } = setup();
    const operation = {
      id: "op_mail",
      session_id: TARGET.sessionId,
      state: "uncertain",
      created_at: "2026-12-28T13:00:00Z",
    };
    respond.mockImplementation(async path => {
      expect(path).toBe("/api/agent-instances/@all/operations?state=uncertain");
      return json({ operations: [operation] });
    });
    const api = createComputerNeedsYouApi({ ...deps, held: computerHeldActions(deps.calls) });
    const target = { ...TARGET, requestId: operation.id };
    await expect(api.read(target)).resolves.toMatchObject({
      held: { operation },
      interaction: { kind: "operation" },
    });
    await expect(api.read({ ...target, sessionId: "other" })).rejects.toMatchObject({
      status: 404,
      code: "operation_not_found",
    });
  });

  it("Should read each request with its session and its exact tool input (US-017.AC-1)", async () => {
    const { api, list } = setup();
    const [studio] = await api.list();

    expect(list).toHaveBeenCalledWith(
      online.computer.id,
      expect.objectContaining({ waiting: true })
    );
    expect(studio?.interactions).toHaveLength(2);
    expect(studio?.sessions?.get("ses_ledger_v2")?.name).toBe(
      "Cut settlement reads over to ledger v2"
    );
    const key = needsYouItemKey(online.computer.id, fixturePermission);
    expect(studio?.permissions?.get(key)?.toolInput).toHaveProperty("command");
  });

  it("Should keep the command of each session when two sessions use one request ID", async () => {
    const { api, list, transcript } = setup();
    const asks = ["ses_one", "ses_two"].map(session_id => ({
      ...fixturePermission,
      session_id,
      interaction_id: `int_${session_id}`,
    }));
    list.mockResolvedValue({
      sessions: asks.map(ask => ({
        ...waiting[0]!,
        id: ask.session_id,
        pending_interactions: [ask],
      })),
      nextCursor: null,
    });
    transcript.mockImplementation(async ({ sessionId }) => {
      const entries = JSON.stringify(fixturePermissionTranscript).replace(
        "make migrate ENV=staging VERSION=0142_partial_refunds",
        `deploy ${sessionId}`
      );
      return { entries: JSON.parse(entries) } as unknown as TranscriptPageData;
    });

    const [studio] = await api.list();
    const commands = asks.map(
      ask => studio?.permissions?.get(needsYouItemKey(online.computer.id, ask))?.toolInput
    );
    expect(commands).toEqual([{ command: "deploy ses_one" }, { command: "deploy ses_two" }]);
  });

  it("Should not take the command of an earlier turn for a request ID that came again", async () => {
    const { api, list } = setup();
    const ask = { ...fixturePermission, turn_id: "turn_later" };
    list.mockResolvedValue({
      sessions: [{ ...waiting[0]!, pending_interactions: [ask] }],
      nextCursor: null,
    });

    const [studio] = await api.list();
    expect(studio?.interactions).toHaveLength(1);
    expect(studio?.permissions?.get(needsYouItemKey(online.computer.id, ask))).toBeUndefined();
  });

  it("Should leave out a question that does not stop the agent", async () => {
    const { api, list } = setup();
    const question = { ...fixtureQuestion, mode: "nonblocking" };
    list.mockResolvedValue({
      sessions: [{ ...waiting[1]!, pending_interactions: [question] }],
      nextCursor: null,
    });
    expect((await api.list())[0]?.interactions).toEqual([]);
  });

  it("Should report each computer by what the phone knows about it", async () => {
    const { api } = setup([online, offline, connecting, notAllowed]);
    const statuses = (await api.list()).map(({ computer }) => [computer.id, computer.status]);
    expect(statuses).toEqual([
      [online.computer.id, "online"],
      [offline.computer.id, "offline"],
      [connecting.computer.id, "connecting"],
    ]);
  });

  it("Should keep the other computers when one does not answer", async () => {
    const second = { ...online, computer: { ...online.computer, id: "cmp_second" } };
    const { api, list } = setup([online, second]);
    list.mockRejectedValueOnce(new ComputerApiError({ status: 0 }));
    const read = await api.list();
    // The first computer is online, so it does not look offline because of one failed read.
    expect(read.map(({ computer, stale }) => [computer.status, stale])).toEqual([
      ["online", true],
      ["online", undefined],
    ]);
    expect(read[1]?.interactions).toHaveLength(2);
  });

  it("Should send only the fields that a phone may send", async () => {
    const { api, respond } = setup();
    const base = "/api/workspaces/ws%2Fplatform/sessions/ses_ledger_v2";
    respond.mockImplementation(async () => json({ outcome: "applied" }));

    const decision = { request_id: "perm_1", turn_id: "turn_1", decision: "allow-once" };
    await api.approve(TARGET, decision);
    await expect(api.answer(TARGET, { choice_index: 1 })).resolves.toEqual({ outcome: "applied" });

    expect(
      respond.mock.calls.map(([path, init]) => [path, JSON.parse(String(init?.body))])
    ).toEqual([
      [`${base}/approve`, decision],
      [`${base}/clarifications/${TARGET.requestId}/answer`, { choice_index: 1 }],
    ]);
  });

  it("Should reject with the code of the computer", async () => {
    const { api, respond } = setup();
    respond.mockResolvedValue(json({ code: "access_unconfirmed" }, 503));
    const refused = api.answer(TARGET, { text: "Yes" });
    await expect(refused).rejects.toMatchObject({ status: 503, code: "access_unconfirmed" });
  });

  it("Should read one request by its ID with its session and computer (US-018.EC-1)", async () => {
    const { api, respond } = setup();
    respond.mockResolvedValue(
      json({
        request_id: TARGET.requestId,
        kind: "clarify",
        status: "pending",
        request: fixtureQuestion,
      })
    );
    await expect(api.read(TARGET)).resolves.toMatchObject({
      computerName: online.computer.name,
      session: { id: "ses_ledger_v2" },
      interaction: { title: fixtureQuestion.title },
      permission: null,
    });
    expect((await api.deviceNames()).get("dev_mac")).toBe("Maya's MacBook");
  });

  describe("watch", () => {
    beforeEach(() => {
      jest.useFakeTimers();
    });
    afterEach(() => {
      jest.useRealTimers();
    });

    it("Should report a change within 5 seconds, also after the stream drops (US-017.EC-1)", async () => {
      const { api, streams, transcript } = setup([online, offline]);
      const onChange = jest.fn();
      const stop = api.watch(onChange);
      await api.list();
      expect(streams.map(({ id }) => id)).toEqual([online.computer.id]);

      // A turn that only makes progress changes no request.
      streams[0]!.handlers.onEvent({ sessionIds: ["ses_ledger_v2"], activityOnly: true });
      await jest.advanceTimersByTimeAsync(1_000);
      expect(onChange).not.toHaveBeenCalled();

      // Many events of one turn give one report.
      streams[0]!.handlers.onEvent({ sessionIds: [] });
      streams[0]!.handlers.onEvent({ sessionIds: [] });
      await jest.advanceTimersByTimeAsync(1_000);
      expect(onChange).toHaveBeenCalledTimes(1);

      streams[0]!.handlers.onError(new ComputerApiError({ status: 0 }));
      await jest.advanceTimersByTimeAsync(WATCH_FALLBACK_MS + 500);
      expect(streams).toHaveLength(2);
      expect(onChange).toHaveBeenCalledTimes(2);

      // The request did not change, so its transcript is not read again.
      await api.list();
      expect(transcript).toHaveBeenCalledTimes(1);

      stop();
      expect(streams[1]!.close).toHaveBeenCalled();
      await jest.advanceTimersByTimeAsync(WATCH_FALLBACK_MS);
      expect(streams).toHaveLength(2);
    });

    it("Should keep the last requests of a computer whose read fails, and read it again", async () => {
      const { api, list, streams } = setup();
      const onChange = jest.fn();
      const stop = api.watch(onChange);
      const [first] = await api.list();

      list.mockRejectedValueOnce(new ComputerApiError({ status: 500 }));
      streams[0]!.handlers.onEvent({ sessionIds: [] });
      await jest.advanceTimersByTimeAsync(1_000);
      const [failed] = await api.list();
      expect(failed).toMatchObject({ computer: { status: "online" }, stale: true });
      expect(failed?.interactions).toEqual(first?.interactions);

      // A computer that fails gets a pause. Then the watch asks for the next read by itself.
      await api.list();
      expect(list).toHaveBeenCalledTimes(2);
      onChange.mockClear();
      await jest.advanceTimersByTimeAsync(2 * WATCH_FALLBACK_MS + 500);
      expect(onChange).toHaveBeenCalled();
      expect((await api.list())[0]?.stale).toBeUndefined();
      stop();
    });

    it("Should read only the computer that changed, and each one from time to time", async () => {
      const second = { ...online, computer: { ...online.computer, id: "cmp_second" } };
      const { api, list, streams } = setup([online, second]);
      const stop = api.watch(jest.fn());
      const readIds = () => list.mock.calls.map(([id]) => id);
      await api.list();
      expect(readIds()).toEqual([online.computer.id, "cmp_second"]);

      list.mockClear();
      streams[1]!.handlers.onEvent({ sessionIds: [] });
      await api.list();
      expect(readIds()).toEqual(["cmp_second"]);

      list.mockClear();
      await jest.advanceTimersByTimeAsync(30_000);
      await api.list();
      expect(readIds()).toEqual([online.computer.id, "cmp_second"]);
      stop();
    });

    it("Should read the computer again after an answer, before its stream reports it", async () => {
      const { api, list, respond } = setup();
      respond.mockImplementation(async () => json({ outcome: "applied" }));
      const stop = api.watch(jest.fn());
      await api.list();
      await api.answer(TARGET, { choice_index: 1 });
      list.mockResolvedValue({ sessions: [], nextCursor: null });
      expect((await api.list())[0]?.interactions).toEqual([]);
      stop();
    });

    it("Should read missing details again by itself, after a longer wait each time", async () => {
      const { api, transcript } = setup();
      transcript.mockResolvedValue({ entries: [] } as unknown as TranscriptPageData);
      const onChange = jest.fn();
      const stop = api.watch(onChange);
      await api.list();
      await api.list();
      expect(transcript).toHaveBeenCalledTimes(1);

      // The stream sends no event. The wait of 1 second ends, and the watch reports it.
      await jest.advanceTimersByTimeAsync(1_300);
      expect(onChange).toHaveBeenCalledTimes(1);
      await api.list();
      await jest.advanceTimersByTimeAsync(1_500);
      await api.list();
      expect(transcript).toHaveBeenCalledTimes(2);

      transcript.mockResolvedValue({
        entries: fixturePermissionTranscript,
      } as unknown as TranscriptPageData);
      await jest.advanceTimersByTimeAsync(1_000);
      expect(onChange).toHaveBeenCalledTimes(2);
      const [studio] = await api.list();
      const key = needsYouItemKey(online.computer.id, fixturePermission);
      expect(studio?.permissions?.get(key)?.toolInput).toHaveProperty("command");

      stop();
      expect(jest.getTimerCount()).toBe(0);
    });

    it("Should read missing details at once when the user refreshes", async () => {
      const { api, transcript } = setup();
      const found = { entries: fixturePermissionTranscript } as unknown as TranscriptPageData;
      transcript.mockResolvedValueOnce({ entries: [] } as unknown as TranscriptPageData);
      transcript.mockResolvedValue(found);
      const stop = api.watch(jest.fn());
      const key = needsYouItemKey(online.computer.id, fixturePermission);
      await api.list();

      // The wait still runs, so an automatic read leaves the transcript alone.
      expect((await api.list())[0]?.permissions?.get(key)).toBeUndefined();
      expect(transcript).toHaveBeenCalledTimes(1);

      const [studio] = await api.list({ readMissing: true });
      expect(studio?.permissions?.get(key)?.toolInput).toHaveProperty("command");
      expect(transcript).toHaveBeenCalledTimes(2);
      stop();
    });

    it("Should space the reports of a busy computer and lose no change", async () => {
      const { api, streams } = setup();
      const onChange = jest.fn();
      const stop = api.watch(onChange);
      await api.list();

      for (let elapsed = 0; elapsed < 10_000; elapsed += 100) {
        streams[0]!.handlers.onEvent({ sessionIds: [] });
        await jest.advanceTimersByTimeAsync(100);
      }
      const reports = onChange.mock.calls.length;
      expect(reports).toBeGreaterThanOrEqual(4);
      expect(reports).toBeLessThanOrEqual(10_000 / REPORT_GAP_MS + 1);

      // The last change has its own report.
      await jest.advanceTimersByTimeAsync(REPORT_GAP_MS);
      expect(onChange).toHaveBeenCalledTimes(reports + 1);
      stop();
    });
  });
});
