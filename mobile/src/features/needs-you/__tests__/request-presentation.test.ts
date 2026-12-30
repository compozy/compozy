import type { InteractionResolver, InteractionState } from "@compozy/client-core";
import { fixtureRequests } from "@/data/needs-you-fixtures";
import { presentOutcome, problemText } from "../interaction-copy";
import { choiceVariant, permissionChoiceLayout } from "../permission-choices";
import {
  changeSummary,
  describePermission,
  detailsShown,
  permissionTitle,
} from "../permission-request";
describe("permission choices", () => {
  const choice = (decision: string, destructive = false) => ({ decision, destructive });
  const ids = (choices: readonly { decision: string }[]) => choices.map(({ decision }) => decision);

  it("Should make the one-time approval the main action only with the request details", () => {
    const allowOnce = choice("allow-once");
    expect(choiceVariant(allowOnce, { detailsShown: true })).toBe("primary");
    expect(choiceVariant(allowOnce, { detailsShown: false })).toBe("secondary");
    expect(choiceVariant(allowOnce, { detailsShown: true, risk: "irreversible" })).toBe(
      "destructive"
    );
    expect(choiceVariant(choice("allow-always"), { detailsShown: true })).toBe("secondary");
  });

  it("Should put decisions that it does not know in the row, and lose none", () => {
    const offered = [
      choice("publish"),
      choice("publish-and-tag"),
      choice("skip", true),
      choice("ask-later"),
    ];
    const { row, more } = permissionChoiceLayout(offered);
    expect(ids(row)).toEqual(["skip", "publish", "publish-and-tag"]);
    expect(ids(more)).toEqual(["ask-later"]);
  });
});

describe("presentOutcome", () => {
  const first = (resolvedBy: InteractionResolver): InteractionState => ({
    kind: "already-answered",
    decision: "reject-once",
    resolvedBy,
    resolvedAt: null,
  });
  const device = (deviceName: string | null) =>
    first({ kind: "device", deviceId: "dev_01", deviceName });

  it.each<[InteractionState, string, string]>([
    [
      device("iPhone 17 Pro"),
      "Already answered on iPhone 17 Pro",
      "Já respondida em iPhone 17 Pro",
    ],
    [device(null), "Already answered on another device", "Já respondida em outro dispositivo"],
    [
      first({ kind: "computer" }),
      "Already answered on the computer",
      "Já respondida no computador",
    ],
    [
      first({ kind: "agent", sessionId: "sess-7" }),
      "Already answered by an agent",
      "Já respondida por um agente",
    ],
    [{ kind: "expired" }, "This request expired.", "Esta solicitação expirou."],
    [{ kind: "canceled" }, "This request was canceled.", "Esta solicitação foi cancelada."],
    [
      { kind: "queue-full" },
      "The session queue is full. Try again when it has space.",
      "A fila da sessão está cheia. Tente de novo quando houver espaço.",
    ],
    [
      { kind: "unavailable" },
      "This request is no longer available.",
      "Esta solicitação não está mais disponível.",
    ],
  ])("Should name the outcome %j in each language (US-018.EC-1)", (state, en, pt) => {
    expect(presentOutcome(state, { question: false }, "en").title).toBe(en);
    expect(presentOutcome(state, { question: false }, "pt-BR").title).toBe(pt);
  });
});

describe("problemText", () => {
  it("Should say which computer failed, also while the phone does not know its name", () => {
    expect(problemText("unreachable", "Studio", "en")).toMatch(/^Can't reach Studio\./);
    expect(problemText("unreachable", "", "en")).toMatch(/^Can't reach your computer\./);
    expect(problemText("refused", "", "pt-BR")).toMatch(/^Seu computador não aceitou a resposta\./);
  });
});

describe("describePermission", () => {
  const { permission } = fixtureRequests.fileChange;
  if (!permission) throw new Error("The fixture needs a permission request.");

  it("Should show only the changed lines of an edit and the lines around them", () => {
    const change = describePermission(permission);
    if (change?.kind !== "change") throw new Error("The edit is not a file change.");
    expect(change).toMatchObject({ path: "config/checkout/rollout.yaml", added: 2, removed: 1 });
    expect(change.lines).toContainEqual({ kind: "context", text: "  brazil: 25" });
    expect(change.lines[0]).toEqual({ kind: "context", text: "canary:" });
    expect(change.lines.at(-1)).toEqual({ kind: "context", text: "owner: payments" });
  });

  it("Should count the changed lines with the plural of the language", () => {
    const change = describePermission(permission);
    if (change?.kind !== "change") throw new Error("The edit is not a file change.");
    expect(changeSummary(change, "en")).toBe("2 lines added, 1 line removed");
    expect(changeSummary(change, "pt-BR")).toBe("2 linhas adicionadas, 1 linha removida");
  });

  it("Should keep the words of the agent and the name of a tool in each language", () => {
    expect(permissionTitle("mcp__linear__create_issue", null, "en")).toBe(
      "Use create issue (Linear)"
    );
    expect(permissionTitle("mcp__linear__create_issue", null, "pt-BR")).toBe(
      "Usar create issue (Linear)"
    );
    expect(permissionTitle("Deploy the site", null, "pt-BR")).toBe("Deploy the site");
  });

  it("Should show the raw input of a command with an argument that is not text", () => {
    const toolInput = { command: "git", args: ["push", { force: true }] };
    const subject = describePermission({ ...permission, toolInput });
    expect(subject?.kind === "text" && subject.text).toContain('"force": true');
  });

  it("Should show the command line of a command that runs in the background", () => {
    const toolInput = { command: "make dev", run_in_background: true };
    expect(describePermission({ ...permission, toolInput })).toEqual({
      kind: "command",
      text: "make dev",
    });
  });

  it.each<[string, Record<string, unknown>, string]>([
    [
      "a command with an environment",
      { command: "make", env: { STAGE: "prod" } },
      '"STAGE": "prod"',
    ],
    [
      "an edit tool with a command",
      { command: "insert", path: "a.txt", text: "b" },
      '"path": "a.txt"',
    ],
    ["a new file with a mode", { path: "a.sh", content: "ls", mode: "0755" }, '"mode": "0755"'],
  ])("Should show the raw input of %s, so no field is hidden", (_name, toolInput, field) => {
    const subject = describePermission({ ...permission, toolInput });
    expect(subject?.kind === "text" && subject.text).toContain(field);
  });

  it("Should use the resource only without an input, and never as the full request", () => {
    const shown = (request: typeof permission) => {
      const subject = describePermission(request);
      return { subject, complete: detailsShown(request, subject, request.toolName) };
    };
    const file = { ...permission, toolInput: {}, resource: "config/rollout.yaml" };
    expect(shown(file)).toEqual({
      subject: { kind: "resource", text: "config/rollout.yaml" },
      complete: false,
    });
    expect(shown({ ...file, resource: file.toolName })).toEqual({ subject: null, complete: false });
    expect(shown({ ...file, toolInput: { limit: 5 } })).toMatchObject({
      subject: { kind: "text" },
      complete: true,
    });
  });

  it("Should show the raw input when one edit has an unknown form", () => {
    const toolInput = {
      file_path: "a.txt",
      edits: [{ old_string: "a", new_string: "b" }, { patch: "@@ -1 +1 @@" }],
      content: "b",
    };
    const subject = describePermission({ ...permission, toolInput });
    expect(subject).toMatchObject({ kind: "text" });
    expect(subject?.kind === "text" && subject.text).toContain("@@ -1 +1 @@");
  });
});
