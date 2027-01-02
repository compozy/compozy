import { createPromptSend } from "@compozy/client-core";

import { createComputerSessionsApi, type ComputerTransport } from "../computer-sessions";
import { fixtureLabelCatalog } from "../fixture-session-details";
import { sessionRuntimeProjection } from "../session-runtime";

const REF = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };
const SESSION = "/api/workspaces/ws_platform/sessions/ses_replay";
const [urgent, high] = fixtureLabelCatalog.labels;

const session = {
  id: REF.sessionId,
  workspace_id: REF.workspaceId,
  agent_name: "coder",
  state: "active",
  runtime: { status: "ready", selection_revision: 4 },
};

type Answer = { status?: number; body: unknown };

/** A computer that answers each route with one body, and records what the phone sent. */
function setup(
  routes: Record<string, Answer | ((url: URL) => Answer)>,
  transport: Partial<ComputerTransport> = {}
) {
  const answers: Record<string, Answer | ((url: URL) => Answer)> = {
    "GET /api/workspaces": { body: { workspaces: [{ id: "ws_platform", name: "platform" }] } },
    [`GET ${SESSION}`]: { body: { session } },
    ...routes,
  };
  const requests: { route: string; url: URL; body: unknown }[] = [];
  const fetchFor = () => async (path: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(path), "http://computer");
    const route = `${init?.method ?? "GET"} ${url.pathname}`;
    requests.push({ route, url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const found = answers[route];
    const answer = typeof found === "function" ? found(url) : found;
    return new Response(JSON.stringify(answer?.body ?? {}), {
      status: answer ? (answer.status ?? 200) : 404,
    });
  };
  const unused = () => {
    throw new Error("The test does not use this call.");
  };
  const api = createComputerSessionsApi(
    {
      fetchFor,
      dataUriFetchFor: unused,
      openStream: unused,
      encodeMultipart: unused,
      readFile: unused,
      ...transport,
    },
    { read: async () => [], write: async () => undefined }
  );
  const sent = (route: string) => requests.filter(request => request.route === route);
  return { api, answers, sent };
}

const rootLabels = (ids: string[], catalog = fixtureLabelCatalog.revision) => ({
  body: { root_id: REF.sessionId, revision: "r2", catalog_revision: catalog, label_ids: ids },
});

describe("createComputerSessionsApi", () => {
  it("Should keep automatic reads separate from explicit session and family acknowledgement", async () => {
    const one = `POST ${SESSION}/mark-seen`;
    const family = "POST /api/sessions/mark-seen";
    const roster = `GET ${SESSION}/subagents`;
    const { api, sent } = setup({
      [one]: { body: {} },
      [family]: { body: { marked: 2, acknowledged: 1, skipped: 0, failures: [] } },
      [roster]: { body: { subagents: [], next_cursor: null } },
      [`GET ${SESSION}`]: {
        body: {
          session: { ...session, attention_acknowledgeable: true, attention_acknowledged: false },
        },
      },
    });
    expect(await api.get(REF)).toMatchObject({
      attention_acknowledgeable: true,
      attention_acknowledged: false,
    });
    await api.markSeen(REF);
    await api.markSeen(REF, { acknowledgeBlockers: true });
    expect(sent(one).map(request => request.body)).toEqual([
      undefined,
      { acknowledge_blockers: true },
    ]);
    await api.markFamilySeen(REF);
    expect(sent(family)[0]?.body).toEqual({
      root_session_id: REF.sessionId,
      acknowledge_blockers: true,
    });
    await api.subagents(REF, "next");
    expect(sent(roster)[0]?.url.searchParams.get("cursor")).toBe("next");
  });

  it("Should read the day cards of an agent with the only query that the computer opens to a phone", async () => {
    const route = "GET /api/agent-instances/inst_1/day-cards";
    const card = { anchor_report_id: "rep_1", day: "2026-12-21" };
    const { api, sent } = setup({ [route]: { body: { day_cards: [card] } } });
    expect(await api.dayCards(REF.computerId, "inst_1", 14)).toEqual([card]);
    expect(sent(route)[0]?.url.search).toBe("?limit=14");
    await expect(api.dayCards(REF.computerId, "inst_unknown", 14)).rejects.toMatchObject({
      status: 404,
    });
  });

  it.each([true, false])(
    "Should read all profiles and widen only a safe stream (%s)",
    async safe => {
      const work = { ...session, profile_name: "work" };
      const openStream = jest.fn(() => ({ close: jest.fn() }));
      const { api, sent } = setup(
        {
          "GET /api/sessions": { body: { sessions: [work], page: { has_more: false } } },
          [`GET ${SESSION}`]: { body: { session: work } },
        },
        { openStream, canWatchAllProfiles: () => safe }
      );
      await api.list(REF.computerId);
      await api.list(REF.computerId, { waiting: true });
      expect((await api.get(REF)).profile_name).toBe("work");
      await api.list(REF.computerId, { waiting: true, profile: "design" });
      expect(sent("GET /api/sessions").at(-1)!.url.searchParams.get("profile")).toBe("design");
      expect(sent("GET /api/sessions").at(-1)!.url.searchParams.has("all_profiles")).toBe(false);
      const every = sent("GET /api/sessions").slice(0, -1);
      for (const request of [...every, ...sent(`GET ${SESSION}`)]) {
        expect(request.url.searchParams.get("all_profiles")).toBe("true");
      }
      api.watchList(REF.computerId, { onEvent: jest.fn(), onError: jest.fn(), onClose: jest.fn() });
      expect(openStream).toHaveBeenCalledWith(
        REF.computerId,
        "/api/sessions/catalog-stream?all_workspaces=true" + (safe ? "&all_profiles=true" : ""),
        null,
        expect.any(Function),
        expect.any(Object)
      );
    }
  );

  it("Should report later refusals from HTTP and the bridge while preserving the caller's error", async () => {
    const reportFailure = jest.fn();
    let refuse: () => void = () => {
      throw new Error("Stream did not open.");
    };
    const { api } = setup(
      {
        [`GET ${SESSION}`]: { status: 403, body: { diagnostic: { code: "remote_scope_denied" } } },
      },
      {
        reportFailure,
        openStream: (_id, _path, _cursor, _onEvent, handlers) => {
          refuse = () =>
            handlers.onError?.(Object.assign(new Error("Refused"), { code: "access_unconfirmed" }));
          return { close: jest.fn() };
        },
      }
    );
    await expect(api.get(REF)).rejects.toMatchObject({ code: "remote_scope_denied" });
    expect(reportFailure).toHaveBeenCalledWith(REF.computerId, "remote_scope_denied");
    const onError = jest.fn();
    api.watchList(REF.computerId, { onEvent: jest.fn(), onError, onClose: jest.fn() });
    refuse();
    expect(onError).toHaveBeenCalledWith(expect.objectContaining({ code: "access_unconfirmed" }));
    expect(reportFailure).toHaveBeenCalledWith(REF.computerId, "access_unconfirmed");
  });

  it("Should read the missing binding and unbind only that worktree in the same project", async () => {
    const missing = { worktree_id: "wt+old", worktree_name: "topic", worktree_missing: true };
    const route = `DELETE ${SESSION}/worktree`;
    const { api, sent } = setup({
      [`GET ${SESSION}`]: { body: { session: { ...session, ...missing } } },
      [route]: { body: { session } },
    });
    expect(await api.get(REF)).toMatchObject(missing);
    expect((await api.unbindWorktree(REF, missing.worktree_id)).worktree_id).toBeUndefined();
    expect(sent(route)).toHaveLength(1);
    expect(sent(route)[0]!.url.search).toBe("?expected_worktree_id=wt%2Bold");
    expect(sent(route)[0]!.body).toBeUndefined();
  });

  it("Should distinguish a resolved worktree from an unknown directory without retaining the path", async () => {
    const bound = { ...session, worktree_id: "wt_topic" };
    const { api, answers } = setup({ [`GET ${SESSION}`]: { body: { session: bound } } });
    expect((await api.get(REF)).worktree_missing).toBeUndefined();
    answers[`GET ${SESSION}`] = { body: { session: { ...bound, working_dir: "/wt/topic" } } };
    const restored = await api.get(REF);
    expect(restored.worktree_missing).toBe(false);
    expect(restored).not.toHaveProperty("working_dir");
  });

  it("Should show the new labels in every session answer after a label change", async () => {
    const { api, answers } = setup({
      "GET /api/sessions": {
        body: { sessions: [{ ...session, session_labels: [urgent] }], page: { has_more: false } },
      },
      "GET /api/session-labels": { body: fixtureLabelCatalog },
      [`PATCH ${SESSION}/labels`]: rootLabels([high!.id]),
      [`POST ${SESSION}/pin`]: { body: { session } },
      [`GET ${SESSION}/labels`]: rootLabels([]),
    });
    await api.list(REF.computerId);
    expect((await api.get(REF)).session_labels).toEqual([urgent]);

    const change = { expected_revision: "r1", catalog_revision: "labels-1", add: [high!.id] };
    await expect(api.changeLabels(REF, change)).resolves.toMatchObject({ label_ids: [high!.id] });
    expect((await api.get(REF)).session_labels).toEqual([high]);
    expect((await api.setPinned(REF, true)).session_labels).toEqual([high]);

    // The label sheet reads the labels again, and another device can have changed them.
    await api.labels(REF);
    expect((await api.get(REF)).session_labels).toEqual([]);

    // A newer catalog that does not load leaves no names, so the old labels must not come back.
    answers[`PATCH ${SESSION}/labels`] = rootLabels([urgent!.id], "labels-2");
    answers["GET /api/session-labels"] = { status: 503, body: {} };
    await expect(api.changeLabels(REF, change)).resolves.toMatchObject({ revision: "r2" });
    expect((await api.get(REF)).session_labels).toBeUndefined();
  });

  it("Should show the new name of a project after a minute, and nothing after a sign-out", async () => {
    const { api, answers, sent } = setup({
      "GET /api/sessions": {
        body: {
          sessions: [
            { ...session, session_labels: [urgent] },
            { ...session, id: "ses_2" },
          ],
          page: { has_more: false },
        },
      },
    });
    const now = jest.spyOn(Date, "now").mockReturnValue(0);
    const projects = async () => (await api.list(REF.computerId)).projects;
    const reads = () => sent("GET /api/workspaces").length;
    await projects();
    answers["GET /api/workspaces"] = {
      body: { workspaces: [{ id: "ws_platform", name: "payments" }] },
    };

    now.mockReturnValue(59_000);
    expect(await projects()).toEqual([{ id: "ws_platform", name: "platform" }]);
    expect(reads()).toBe(1);

    now.mockReturnValue(60_000);
    await projects();
    expect(await projects()).toEqual([{ id: "ws_platform", name: "payments" }]);
    expect(reads()).toBe(2);

    api.reset();
    expect((await api.get(REF)).session_labels).toBeUndefined();
    expect(reads()).toBe(3);
    now.mockRestore();
  });

  it("Should send the order and each facet as the computer reads them", async () => {
    const { api, sent } = setup({
      "GET /api/sessions": {
        body: { sessions: [], page: { has_more: false } },
      },
    });
    const query = async (options: Parameters<typeof api.list>[1]) => {
      await api.list(REF.computerId, options);
      return sent("GET /api/sessions").at(-1)!.url.searchParams;
    };
    const filtered = await query({
      order: { sort: "name" },
      query: {
        projects: { match: "is_not", values: ["ws_platform", "ws_docs"] },
        kinds: { match: "is", values: ["subagent"] },
        models: { match: "is", values: ["claude/*"] },
        excludedLabelIds: [urgent!.id],
        automation: true,
      },
    });
    expect(filtered.get("sort")).toBe("name");
    expect(filtered.getAll("workspace_ids")).toEqual(["ws_platform", "ws_docs"]);
    expect(filtered.get("workspace_match")).toBe("is_not");
    expect(filtered.getAll("kind")).toEqual(["subagent"]);
    expect(filtered.has("kind_match")).toBe(false);
    expect(filtered.getAll("model")).toEqual(["claude/*"]);
    expect(filtered.getAll("exclude_label")).toEqual([urgent!.id]);
    // The list leaves both out until a facet asks for them.
    expect(filtered.get("subagents")).toBe("include");
    expect(filtered.get("exclude_automation")).toBe("false");

    const byLabel = await query({ order: { labelGroupId: "grp_priority" } });
    expect(byLabel.get("sort")).toBe("label");
    expect(byLabel.get("label_sort_group")).toBe("grp_priority");
    expect(byLabel.get("subagents")).toBe("exclude");
  });

  it("Should send only the runtime fields that a phone can set", async () => {
    const { api, sent } = setup({
      [`PUT ${SESSION}/runtime`]: { body: { session } },
      [`DELETE ${SESSION}/runtime`]: { body: { session } },
    });
    const allowed = {
      provider: "claude",
      model: "claude-opus-5-6",
      reasoning_effort: "high" as const,
      speed: "fast" as const,
    };
    // The runtime of a session payload also carries the ACP options.
    const saved = { ...allowed, acp_options: [{ id: "mode", value_id: "plan" }] };
    await api.setRuntime(REF, saved, 4);
    expect(sent(`PUT ${SESSION}/runtime`)[0]!.body).toEqual({
      expected_revision: 4,
      runtime: allowed,
    });
    await api.clearRuntime(REF, 5);
    expect(sent(`DELETE ${SESSION}/runtime`)[0]!.url.search).toBe("?expected_revision=5");
  });

  it("Should use the v0.8.19 runtime route before the first message and keep the prompt free of overrides", async () => {
    const lastKnown = { provider: "claude", model: "claude-opus-5-6", reasoning_effort: "medium" };
    const runtime = { status: "unbound", selection_revision: 0, last_known: lastKnown };
    const created = { ...session, runtime };
    const selected = {
      provider: "codex",
      model: "gpt-6-astra",
      reasoning_effort: "high",
      speed: "fast" as const,
    };
    const saved = { ...created, runtime: { ...runtime, selection_revision: 1, selected } };
    const { api, sent } = setup({
      "POST /api/sessions": { status: 201, body: { session: created } },
      [`PUT ${SESSION}/runtime`]: { body: { session: saved } },
      [`POST ${SESSION}/prompt`]: { status: 202, body: { prompt: { message_id: "first" } } },
    });
    const empty = await api.create(REF.computerId, {
      workspaceId: REF.workspaceId,
      agentName: "coder",
      idempotencyKey: "create",
    });
    expect(sent("GET /api/workspaces")).toHaveLength(0);
    expect(sessionRuntimeProjection(empty.runtime).current).toEqual(lastKnown);
    expect(sent(`POST ${SESSION}/prompt`)).toHaveLength(0);
    const next = await api.setRuntime(REF, selected, empty.runtime.selection_revision);
    expect(sent(`PUT ${SESSION}/runtime`)[0]!.body).toEqual({
      expected_revision: 0,
      runtime: selected,
    });
    expect(sessionRuntimeProjection(next.runtime).current).toEqual(selected);
    await api.sendPrompt(
      REF,
      createPromptSend({ text: "Review the report" }, () => "first")
    );
    expect(sent(`POST ${SESSION}/prompt`)[0]!.body).toEqual({
      message: "Review the report",
      message_id: "first",
      idempotency_key: "first",
    });
  });

  it.each(["workspace", "agent_name"])(
    "Should not retry a refused %s without a creation key",
    async field => {
      const { api, sent } = setup({
        "POST /api/sessions": {
          status: 403,
          body: { code: "field_not_allowed_for_device_kind", field },
        },
      });
      await expect(
        api.create(REF.computerId, {
          workspaceId: REF.workspaceId,
          agentName: "coder",
          idempotencyKey: "create",
        })
      ).rejects.toMatchObject({ field });
      expect(sent("POST /api/sessions")).toHaveLength(1);
    }
  );

  it("Should start a session on an older computer, which refuses the key", async () => {
    let refused = false;
    const { api, sent } = setup({
      "POST /api/sessions": () => {
        if (refused) return { status: 201, body: { session } };
        refused = true;
        return { status: 403, body: { code: "field_not_allowed_for_device_kind", error: "No." } };
      },
    });
    const input = { workspaceId: REF.workspaceId, agentName: "coder", idempotencyKey: "start-1" };
    await expect(api.create(REF.computerId, input)).resolves.toMatchObject({ id: REF.sessionId });

    const fields = { workspace: REF.workspaceId, agent_name: "coder" };
    expect(sent("POST /api/sessions").map(request => request.body)).toEqual([
      { ...fields, idempotency_key: "start-1" },
      fields,
    ]);
  });

  it("Should map the runtime options of the computer", async () => {
    const { api } = setup({
      "GET /api/mobile/runtime-options": {
        body: {
          providers: [
            {
              id: "claude",
              display_name: "Claude",
              models: [
                {
                  id: "claude-opus-5-6",
                  display_name: "Opus 5.6",
                  reasoning_efforts: ["low", "high"],
                  speeds: ["normal", "fast"],
                },
              ],
            },
          ],
        },
      },
    });
    await expect(api.runtimeOptions(REF.computerId)).resolves.toEqual({
      providers: [
        {
          id: "claude",
          name: "Claude",
          models: [
            {
              id: "claude-opus-5-6",
              name: "Opus 5.6",
              efforts: ["low", "high"],
              defaultEffort: null,
              speeds: ["normal", "fast"],
            },
          ],
        },
      ],
    });
  });

  it("Should read patches in requests that the computer accepts, in the order of the files", async () => {
    const { api, sent } = setup({
      [`GET ${SESSION}/changes/patches`]: url => ({
        body: {
          revision: "c1",
          patches: url.searchParams.getAll("path").map(path => ({ path, fingerprint: path })),
        },
      }),
    });
    const files = [
      ...Array.from({ length: 21 }, (_, index) => ({ path: `src/file-${index}.ts` })),
      { path: "docs/new.md", old_path: "docs/old.md" },
      { path: "a".repeat(2700) },
    ];
    const patches = await api.changePatches(REF, "c1", files);
    expect(patches.map(patch => patch.path)).toEqual(files.map(file => file.path));

    const queries = sent(`GET ${SESSION}/changes/patches`).map(request => request.url.searchParams);
    expect(queries.map(query => query.getAll("path").length)).toEqual([20, 2, 1]);
    // Both lists pair by position, so a file that kept its name sends an empty old path.
    expect(queries.map(query => query.getAll("old_path"))).toEqual([[], ["", "docs/old.md"], []]);
    expect(queries.every(query => query.get("revision") === "c1")).toBe(true);
  });

  it("Should name the sessions of a list change", () => {
    let send: Parameters<ComputerTransport["openStream"]>[3] | undefined;
    const openStream: ComputerTransport["openStream"] = (_id, _path, _cursor, onEvent) => {
      send = onEvent;
      return { close: () => undefined };
    };
    const { api } = setup({}, { openStream });
    const onEvent = jest.fn();
    api.watchList(REF.computerId, { onEvent, onError: jest.fn(), onClose: jest.fn() });

    const report = (event: string, data: unknown) =>
      send!({ id: "1", event, data: JSON.stringify(data) });
    report("session_catalog_changed", { kind: "upserted", session_id: "ses_replay" });
    // A request of a subagent names its parent and the subagent.
    report("session_attention_changed", { session_id: "ses_parent", source_session_id: "ses_sub" });
    report("session_catalog_changed", { kind: "label_catalog", session_id: "" });
    report("session_catalog_changed", { kind: "deleted", session_id: "ses_replay" });
    // A computer with an earlier release does not say that only a turn makes progress.
    report("session_catalog_changed", {
      kind: "upserted",
      session_id: "ses_replay",
      activity_only: true,
    });
    report("heartbeat", {});
    expect(onEvent.mock.calls).toEqual([
      [{ sessionIds: ["ses_replay"] }],
      [{ sessionIds: ["ses_parent", "ses_sub"] }],
      [{ sessionIds: [], wholeList: true }],
      [{ sessionIds: ["ses_replay"], wholeList: true }],
      [{ sessionIds: ["ses_replay"], activityOnly: true }],
    ]);
  });

  it("Should share one change stream of a computer between its owners", () => {
    const streams: {
      report(event: string, data: unknown): void;
      fail(code: string): void;
      close: jest.Mock;
    }[] = [];
    const openStream: ComputerTransport["openStream"] = (
      _id,
      _path,
      _cursor,
      onEvent,
      handlers
    ) => {
      const close = jest.fn();
      streams.push({
        report: (event, data) => onEvent({ id: "1", event, data: JSON.stringify(data) }),
        fail: code => handlers.onError?.(Object.assign(new Error("Lost."), { code })),
        close,
      });
      return { close };
    };
    const { api } = setup({}, { openStream });
    const owner = () => {
      const handlers = { onEvent: jest.fn(), onError: jest.fn(), onClose: jest.fn() };
      return { ...handlers, stream: api.watchList(REF.computerId, handlers) };
    };
    const change = { kind: "upserted", session_id: "ses_replay" };
    const list = owner();
    const session = owner();
    expect(streams).toHaveLength(1);
    streams[0]!.report("session_catalog_changed", change);
    expect(list.onEvent).toHaveBeenCalledTimes(1);
    expect(session.onEvent).toHaveBeenCalledTimes(1);

    // The open session leaves, and the list still needs the stream.
    session.stream.close();
    streams[0]!.report("session_catalog_changed", change);
    expect(session.onEvent).toHaveBeenCalledTimes(1);
    expect(list.onEvent).toHaveBeenCalledTimes(2);
    expect(streams[0]!.close).not.toHaveBeenCalled();

    // In the background the stream waits. A dropped one ends, so the next owner opens another.
    streams[0]!.fail("suspended");
    expect(list.onClose).not.toHaveBeenCalled();
    const next = owner();
    expect(streams).toHaveLength(1);
    streams[0]!.fail("tunnel_lost");
    expect(streams[0]!.close).toHaveBeenCalledTimes(1);
    expect(list.onError).toHaveBeenCalledTimes(2);
    expect(list.onClose).toHaveBeenCalledTimes(1);
    expect(next.onClose).toHaveBeenCalledTimes(1);

    const later = owner();
    expect(streams).toHaveLength(2);
    list.stream.close();
    expect(streams[1]!.close).not.toHaveBeenCalled();
    later.stream.close();
    expect(streams[1]!.close).toHaveBeenCalledTimes(1);
  });

  it("Should unwrap the result of a prompt and of a queued message", async () => {
    const result = { status: "accepted", message_id: "m1", queue_position: 0 };
    const input = { id: "q2", status: "queued", text: "Edited" };
    const { api, sent } = setup({
      [`POST ${SESSION}/prompt`]: { status: 202, body: { prompt: result } },
      [`PUT ${SESSION}/prompt/queue/q1`]: { body: { input } },
      [`POST ${SESSION}/prompt/queue/q2/steer`]: { status: 202, body: { prompt: result } },
    });
    const identity = { messageId: "m2", idempotencyKey: "k2" };
    await expect(
      api.sendPrompt(
        REF,
        createPromptSend({ text: "Go" }, () => "id")
      )
    ).resolves.toEqual(result);
    await expect(api.replaceQueued(REF, "q1", "Edited", identity)).resolves.toEqual(input);
    await expect(
      api.steerQueued(REF, "q2", "Edited", identity, { expectedTurnId: "turn_1" })
    ).resolves.toEqual(result);
    expect(sent(`POST ${SESSION}/prompt/queue/q2/steer`)[0]!.body).toEqual({
      text: "Edited",
      message_id: "m2",
      idempotency_key: "k2",
      expected_turn_id: "turn_1",
    });
  });
});
