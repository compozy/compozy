import { createPromptSend } from "@compozy/client-core";

import { createComputerSessionsApi, type ComputerTransport } from "../computer-sessions";
import { fixtureLabelCatalog } from "../fixture-session-details";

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
    report("heartbeat", {});
    expect(onEvent.mock.calls).toEqual([
      [{ sessionIds: ["ses_replay"] }],
      [{ sessionIds: ["ses_parent", "ses_sub"] }],
      [{ sessionIds: [] }],
    ]);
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
