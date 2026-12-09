import { appendFileSync } from "node:fs";

import { Extension } from "__SDK_ROOT__/index.ts";
import { card, stack, text } from "__SDK_ROOT__/transcript/index.ts";

const version = "__FIXTURE_VERSION__";
type Props = { mode?: string; api_key?: string; title?: string; status?: string };
const secret = "sk-live-fixture-sensitive-9231";
const inputSchema = { type: "object", properties: { mode: { type: "string" } } };

const extension = new Extension({
  name: "fixture",
  version,
  description: "Transcript components integration fixture",
  subprocess: { command: "node", args: ["index.cjs"] },
  resources: {
    transcript: {
      components: [
        {
          id: "issue_card",
          name: "IssueCard",
          title: "Fixture issue",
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
  if (props.mode === "issue")
    return card({ title: "ENG-142 Fix login redirect" }, [
      text("The login page redirects to /home after the session expires."),
    ]);
  return card(
    {
      title: props.title ?? version + " " + (props.mode ?? (props.api_key ? "redacted" : "empty")),
    },
    [text(props.api_key ? secret : "Fixture details")]
  );
});

void extension.start();
