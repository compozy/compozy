import { appendFileSync } from "node:fs";

import { Extension } from "__SDK_ROOT__/index.ts";
import { registerProvideSurface } from "__SDK_ROOT__/extension-provide-surface.ts";
import { actions, card, stack, text } from "__SDK_ROOT__/transcript/index.ts";

const version = "__FIXTURE_VERSION__";
const liveFixture = JSON.parse("__LIVE_ENABLED__") as boolean;
const liveSecretEnv = "TRANSCRIPT_FIXTURE_SECRET";
const hasBoundSecret = "__REQUIRED_ENV__".split(",").includes(liveSecretEnv);
type Props = { mode?: string; api_key?: string; title?: string; status?: string };
const secret = "sk-live-fixture-sensitive-9231";
const inputSchema = { type: "object", properties: { mode: { type: "string" } } };

const extension = new Extension({
  name: "fixture",
  version,
  description: "Transcript components integration fixture",
  permissions: { requires: ["sessions/prompt"] },
  ...(hasBoundSecret ? { requires_env: [liveSecretEnv] } : {}),
  subprocess: { command: "node", args: ["index.cjs"] },
  resources: {
    transcript: {
      components: [
        {
          id: "issue_card",
          name: "IssueCard",
          title: "Fixture issue",
          ...(liveFixture ? { live: true } : {}),
          description: "An issue preview with a title",
          args: ["id", "title", "status", "assignee"],
          props_schema: {
            type: "object",
            properties: {
              assignee: { type: "string" },
              status: { type: "string" },
              title: { type: "string" },
              id: { type: "string" },
            },
          },
        },
      ],
    },
  },
});

const result = {
  content: [{ type: "text" as const, text: "tool done" }],
  truncated: false,
  bytes: 0,
  duration_ms: 0,
};
extension.tool<Props>(
  "get_issue",
  { description: "Fetch an issue", readOnly: true, inputSchema, resultComponent: "issue_card" },
  ({ input }) => {
    if (input.mode === "error") return { ...result, metadata: { is_error: true } };
    if (input.mode === "empty") return result;
    if (input.mode === "secret") return { ...result, structured: { api_key: secret } };
    return { ...result, structured: { mode: input.mode ?? "normal" } };
  }
);
extension.tool(
  "unbound",
  { description: "Return a plain result", readOnly: true, inputSchema },
  () => result
);

extension.tool("assign_issue", { description: "Assign the fixture issue", inputSchema }, () => {
  appendFileSync("__COUNTER_PATH__", "assign\n");
  return result;
});

const issueActions = actions([
  { id: "assign", title: "Assign to me", kind: "tool", tool: "assign_issue", input: {} },
  {
    id: "invalid",
    title: "Invalid input",
    kind: "tool",
    tool: "assign_issue",
    input: { mode: 42 },
  },
  {
    id: "other",
    title: "Other extension",
    kind: "tool",
    tool: "ext__other__assign_issue",
    input: {},
  },
  {
    id: "fix",
    title: "Ask agent to fix",
    kind: "prompt_session",
    content: "Investigate and fix ENG-142: Fix login redirect",
  },
  { id: "navigate", title: "Tasks", kind: "navigate", app: "tasks" },
  { id: "copy", title: "Copy issue", kind: "copy", content: "ENG-142" },
  { id: "open", title: "Open issue", kind: "url", url: "https://example.com/issues/ENG-142" },
]);

extension.component<Props>("issue_card", async props => {
  appendFileSync("__COUNTER_PATH__", "render\n");
  if (props.mode === "slow" || props.status === "slow") {
    await new Promise(resolve => setTimeout(resolve, 2000));
  }
  if (props.mode === "timeout") await new Promise(resolve => setTimeout(resolve, 4000));
  if (props.mode === "oversize")
    return stack(
      { direction: "vertical", gap: "sm" },
      Array.from({ length: 500 }, () => text("row"))
    );
  if (props.mode === "crash") process.exit(17);
  if (props.mode === "issue" || props.status === "actions")
    return card({ title: "ENG-142 Fix login redirect" }, [
      text("The login page redirects to /home after the session expires."),
      issueActions,
    ]);
  return card(
    {
      title: props.title ?? version + " " + (props.mode ?? (props.api_key ? "redacted" : "empty")),
    },
    [text(props.api_key ? secret : "Fixture details")]
  );
});

if (liveFixture) {
  const boundSecret = hasBoundSecret ? process.env[liveSecretEnv] : undefined;
  const active = new Map<string, { component: string; revision: number }>();
  extension[registerProvideSurface]("view.provider", [
    {
      method: "view/open",
      handler: (_context, params) => {
        const request = params as {
          view_session: string;
          surface: string;
          component: string;
          props: Props;
          block_id: string;
          session_id: string;
        };
        if (
          request.surface !== "transcript" ||
          request.component !== "issue_card" ||
          request.props.status !== "actions" ||
          !request.block_id ||
          !request.session_id
        ) {
          throw new Error("live view did not receive its transcript descriptor");
        }
        active.set(request.view_session, { component: request.component, revision: 3 });
        return {
          view_session: request.view_session,
          revision: "vr_3",
          generation: 0,
          block: {
            block: "v1",
            root: card({ title: "Live issue" }, [
              actions([
                {
                  id: "fix",
                  kind: "prompt_session",
                  title: "Ask agent to fix",
                  content: "Live revision 3",
                },
                { id: "refresh", kind: "handler", title: "Refresh", handler: "handler_1" },
              ]),
              ...(boundSecret ? [text(`Initial protected value: ${boundSecret}`)] : []),
            ]),
          },
          handlers: ["handler_1"],
        };
      },
    },
    {
      method: "view/event",
      handler: (_context, params) => {
        const event = params as {
          view_session: string;
          seq: number;
          generation: number;
          handler: string;
        };
        const view = active.get(event.view_session);
        if (!view || event.handler !== "handler_1") throw new Error("unknown live handler");
        const from = `vr_${view.revision}`;
        view.revision += 1;
        const to = `vr_${view.revision}`;
        return {
          view_session: event.view_session,
          revision: to,
          generation: event.generation,
          in_reply_to: event.seq,
          patch: {
            view_id: view.component,
            from,
            to,
            ops: [
              {
                op: "replace",
                path: "/root/children/0/props/items/0/content",
                value: `Live revision ${view.revision}`,
              },
              ...(view.revision === 4
                ? [
                    {
                      op: "add",
                      path: "/root/children/0/props/items/-",
                      value: {
                        id: "live-task",
                        title: "Open tasks",
                        kind: "navigate",
                        app: "tasks",
                      },
                    },
                    {
                      op: "add",
                      path: "/root/children/0/props/items/-",
                      value: {
                        id: "unavailable-tool",
                        title: "Run unavailable tool",
                        kind: "tool",
                        tool: "missing_tool",
                        input: {},
                      },
                    },
                  ]
                : []),
              ...(boundSecret
                ? [
                    {
                      op: "replace",
                      path: "/root/children/1/props/content",
                      value: `Updated protected value: ${boundSecret}`,
                    },
                  ]
                : []),
            ],
          },
          ...(boundSecret
            ? { effects: [{ id: "copy-value", copy: { content: `Copied value: ${boundSecret}` } }] }
            : {}),
          handlers: ["handler_1"],
        };
      },
    },
    {
      method: "view/close",
      handler: (_context, params) => {
        const request = params as { view_session: string };
        active.delete(request.view_session);
        return {};
      },
    },
  ]);
}

void extension.start();
