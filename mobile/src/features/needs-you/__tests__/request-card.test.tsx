import type { InteractionResolver, InteractionState } from "@compozy/client-core";
import { LocaleProvider } from "@compozy/i18n/react";
import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { useState } from "react";
import { Dimensions, Text } from "react-native";

import { createFixtureNeedsYou } from "@/data/fixture-needs-you";
import { fixtureRequests, type RequestFixture } from "@/data/needs-you-fixtures";
import { InteractionSlot } from "@/features/sessions/transcript/interaction-slot";

import { presentOutcome, problemText } from "../interaction-copy";
import { NeedsYouStoreProvider } from "../needs-you-context";
import { MOVED_CARDS_GUARD_MS, NeedsYouStore } from "../needs-you-store";
import { choiceVariant, permissionChoiceLayout } from "../permission-choices";
import {
  changeSummary,
  describePermission,
  detailsShown,
  permissionTitle,
} from "../permission-request";
import { RequestCard, type RequestCardProps } from "../request-card";
import { answeredHere, storyEntry } from "../story-entries";

/** A card with the text field that its owner keeps. */
function EditableCard({
  onAnswer,
  request = fixtureRequests.choices,
}: Pick<RequestCardProps, "onAnswer"> & { request?: RequestFixture }) {
  const [draft, setDraft] = useState<RequestCardProps["entry"]["draft"]>("");
  const entry = { ...storyEntry(request, undefined, draft), canAnswerSet: true };
  return <RequestCard entry={entry} onAnswer={onAnswer} onDraft={setDraft} />;
}

const INCOMPLETE = /The full request is not available here/;

const labels = () => screen.getAllByRole("button").map(button => button.props.accessibilityLabel);

describe("RequestCard", () => {
  afterEach(() => jest.restoreAllMocks());

  it("Should show the exact command and keep every choice in reach (US-018)", async () => {
    const onDecide = jest.fn();
    await render(<RequestCard entry={storyEntry(fixtureRequests.command)} onDecide={onDecide} />);

    expect(screen.getByText("go test ./internal/session -run TestStream")).toBeOnTheScreen();
    expect(labels()).toEqual(expect.arrayContaining(["Don't allow", "Always allow", "Allow once"]));
    expect(screen.queryByRole("button", { name: "Never allow" })).toBeNull();

    await fireEvent.press(screen.getByRole("button", { name: "More choices" }));
    await fireEvent.press(screen.getByRole("button", { name: "Never allow" }));
    expect(onDecide).toHaveBeenCalledWith("reject-always");
  });

  it("Should shorten only the visible label of the one-time approval in Portuguese", async () => {
    // Jest reports a font scale of 2, where the choices stack and keep their full labels.
    const phone = { width: 390, height: 844, scale: 3, fontScale: 1 };
    jest.spyOn(Dimensions, "get").mockReturnValue(phone);
    await render(
      <LocaleProvider locale="pt-BR">
        <RequestCard entry={storyEntry(fixtureRequests.command)} />
      </LocaleProvider>
    );
    // Three full Portuguese labels do not fit in one row of a small phone.
    expect(screen.getByText("Permitir")).toBeOnTheScreen();
    expect(labels()).toEqual(
      expect.arrayContaining(["Não permitir", "Sempre permitir", "Permitir uma vez"])
    );
  });

  it("Should say that a long command has more text", async () => {
    await render(<RequestCard entry={storyEntry(fixtureRequests.longCommand)} />);
    const more = screen.getByRole("button", { name: "Show full command" });

    await fireEvent.press(more);
    expect(screen.getByRole("button", { name: "Show less" })).toBeOnTheScreen();
  });

  it("Should warn and only reject when the request details did not arrive", async () => {
    await render(<RequestCard entry={storyEntry(fixtureRequests.noDetails)} />);
    expect(screen.getByText(INCOMPLETE)).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "Don't allow" })).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: /^(Always allow|Allow)/ })).toBeNull();
  });

  it("Should name the fields that the computer hides, and offer no approval", async () => {
    const { interaction } = fixtureRequests.command;
    const asked = {
      ...interaction,
      action: { command: "make deploy" },
      action_complete: false,
      action_hidden_fields: ["env", "credential"],
    };
    await render(<RequestCard entry={storyEntry({ interaction: asked })} />);
    expect(screen.getByText("make deploy")).toBeOnTheScreen();
    expect(screen.getByText(/^Hidden here: env, credential\./)).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: /^(Always allow|Allow)/ })).toBeNull();
  });

  it("Should offer every answer when the pending request has the full action", async () => {
    const { interaction } = fixtureRequests.command;
    const asked = { ...interaction, action: { command: "make deploy" }, action_complete: true };
    await render(<RequestCard entry={storyEntry({ interaction: asked })} />);
    expect(screen.getByText("make deploy")).toBeOnTheScreen();
    expect(screen.queryByText(INCOMPLETE)).toBeNull();
    expect(labels()).toEqual(expect.arrayContaining(["Don't allow", "Always allow", "Allow once"]));
  });

  it.each([
    ["a tool of a server", fixtureRequests.toolInput, "Reconcile the shadow entries"],
    ["a notebook with a path", fixtureRequests.notebook, "refunds.groupby('country').sum()"],
  ])(
    "Should show the input of %s, not only its resource (US-018.AC-1)",
    async (_name, ask, text) => {
      await render(<RequestCard entry={storyEntry(ask)} />);
      expect(screen.getByLabelText(text, { exact: false })).toBeOnTheScreen();
      expect(screen.queryByText(INCOMPLETE)).toBeNull();
    }
  );

  it("Should say that the request is not complete when only the title of the tool arrived", async () => {
    await render(<RequestCard entry={storyEntry(fixtureRequests.noInput)} />);
    expect(screen.getByText(INCOMPLETE)).toBeOnTheScreen();
  });

  it("Should show the arguments of a terminal command and say that nobody can undo it", async () => {
    await render(<RequestCard entry={storyEntry(fixtureRequests.irreversible)} />);
    expect(screen.getByText("git push --force origin release/2026.12")).toBeOnTheScreen();
    expect(screen.getByText("This can't be undone")).toBeOnTheScreen();
    // The computer does not accept an answer to remember for this command.
    expect(labels()).toEqual(expect.arrayContaining(["Don't allow", "Allow once"]));
    expect(screen.queryByRole("button", { name: /^(Always|Never) allow$/ })).toBeNull();
  });

  it("Should ask for the place and the command of a reach question in one card", async () => {
    const onDecide = jest.fn();
    const { reach } = fixtureRequests;
    await render(<RequestCard entry={storyEntry(reach)} onDecide={onDecide} />);

    expect(screen.getByText("claude wants to work in project ws_storefront")).toBeOnTheScreen();
    expect(screen.getByText("git log --oneline")).toBeOnTheScreen();
    expect(screen.queryByText(INCOMPLETE)).toBeNull();
    expect(labels()).toEqual(
      expect.arrayContaining(["Reject", "Allow for this session", "Allow once"])
    );
    await fireEvent.press(screen.getByRole("button", { name: "Allow for this session" }));
    expect(onDecide).toHaveBeenCalledWith("allow-session");
  });

  it("Should keep the place and only the rejection when the reach details did not arrive", async () => {
    const { interaction } = fixtureRequests.reach;
    await render(<RequestCard entry={storyEntry({ interaction })} />);
    expect(screen.getByText("claude wants to work in ws_storefront")).toBeOnTheScreen();
    expect(screen.getByText(INCOMPLETE)).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "Reject" })).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: /^Allow/ })).toBeNull();
  });

  it("Should name the project and the computer before the reach details arrive", async () => {
    const { interaction } = fixtureRequests.reach;
    const asked = {
      ...interaction,
      agent: "claude",
      place: {
        label: "computer cmp_studio in workspace ws_storefront",
        computer_id: "cmp_studio",
        computer_name: "Mac Studio",
        workspace_id: "ws_storefront",
        workspace_name: "storefront",
      },
      action: { command: "git", args: ["log", "--oneline"] },
    };
    await render(<RequestCard entry={storyEntry({ interaction: asked })} />);
    expect(
      screen.getByText("claude wants to work in computer Mac Studio · project storefront")
    ).toBeOnTheScreen();
    expect(screen.getByText("git log --oneline")).toBeOnTheScreen();
    // The computer did not say that this row has the full action.
    expect(screen.getByText(INCOMPLETE)).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: /^Allow/ })).toBeNull();
  });

  it.each([
    ["en", /All projects/],
    ["pt-BR", /Todos os projetos/],
  ] as const)(
    "Should say in %s that a reach question covers every project",
    async (locale, all) => {
      const { interaction } = fixtureRequests.reach;
      const asked = {
        ...interaction,
        agent: "claude",
        place: { label: "all projects", all_profiles: "true" },
        action: { command: "git", args: ["log"] },
        action_complete: true,
      };
      await render(
        <LocaleProvider locale={locale}>
          <RequestCard entry={storyEntry({ interaction: asked })} />
        </LocaleProvider>
      );
      expect(screen.getByText(all)).toBeOnTheScreen();
    }
  );

  it("Should say that the rejection of a place lasts for the session", async () => {
    const entry = storyEntry(fixtureRequests.reach, answeredHere("reject-always"));
    await render(<RequestCard entry={entry} />);
    expect(screen.getByText("Rejected for this session")).toBeOnTheScreen();
  });

  it("Should send a choice at one tap and a text with the send button (US-019)", async () => {
    const onAnswer = jest.fn();
    await render(<EditableCard onAnswer={onAnswer} />);

    await fireEvent.press(screen.getByRole("button", { name: "Above the amount" }));
    expect(onAnswer).toHaveBeenLastCalledWith({ choiceIndex: 0 });

    await fireEvent.press(screen.getByRole("button", { name: "Write an answer" }));
    await fireEvent.changeText(screen.getByLabelText("Your answer"), "Next to the amount");
    await fireEvent.press(screen.getByRole("button", { name: "Send answer" }));
    expect(onAnswer).toHaveBeenLastCalledWith({ text: "Next to the amount" });
  });

  it("Should retain each step until one final answer", async () => {
    const onAnswer = jest.fn();
    await render(<EditableCard request={fixtureRequests.batch} onAnswer={onAnswer} />);
    await fireEvent.changeText(screen.getByLabelText("Your answer"), "main");
    await fireEvent.press(screen.getByRole("button", { name: "Next" }));
    await fireEvent.press(screen.getByRole("radio", { name: "Yes" }));
    await fireEvent.press(screen.getByRole("button", { name: "Back" }));
    expect(screen.getByDisplayValue("main")).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole("button", { name: "Next" }));
    await fireEvent.press(screen.getByRole("button", { name: "Next" }));
    expect(onAnswer).not.toHaveBeenCalled();
    await fireEvent.changeText(screen.getByLabelText("Your answer"), "Iris");
    await fireEvent.press(screen.getByRole("button", { name: "Send answer" }));
    expect(onAnswer).toHaveBeenCalledWith({
      answers: [{ text: "main" }, { choiceIndex: 0 }, { text: "Iris" }],
    });
  });
  it("Should send a set of choices in Portuguese", async () => {
    const onAnswer = jest.fn();
    await render(
      <LocaleProvider locale="pt-BR">
        <EditableCard request={fixtureRequests.multiple} onAnswer={onAnswer} />
      </LocaleProvider>
    );
    await fireEvent.press(screen.getByRole("checkbox", { name: "Serra" }));
    await fireEvent.press(screen.getByRole("checkbox", { name: "Andes Pay" }));
    await fireEvent.press(screen.getByRole("button", { name: "Enviar resposta" }));
    expect(onAnswer).toHaveBeenCalledWith({ answers: [{ choiceIndices: [0, 2] }] });
  });

  it.each([
    ["a group of questions", fixtureRequests.batch],
    ["several choices", fixtureRequests.multiple],
  ])("Should send %s to the computer", async (_name, request) => {
    await render(<RequestCard entry={storyEntry(request)} />);
    expect(screen.getByText(/^Answer on your computer\./)).toBeOnTheScreen();
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });
});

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

describe("InteractionSlot", () => {
  const session = {
    computerId: "cmp_studio",
    workspaceId: "ws_northstar",
    sessionId: "sess_flaky",
  };
  const COMPOSER = "The composer";
  const { command, fileChange, choices } = fixtureRequests;

  const inSession = (...requests: RequestFixture[]) =>
    requests.map(({ interaction }) => ({ ...interaction, session_id: session.sessionId }));

  async function dock(...requests: RequestFixture[]) {
    const confirm = jest.fn(async () => true);
    const deviceId = "dev_phone";
    const api = createFixtureNeedsYou([], { deviceId, latencyMs: 0 });
    api.canAnswerSet = computerId => computerId === session.computerId;
    const approve = jest.spyOn(api, "approve");
    const store = new NeedsYouStore({ api, selfDeviceId: deviceId });
    const slot = (open: readonly RequestFixture[]) => (
      <NeedsYouStoreProvider store={store} confirm={confirm}>
        <InteractionSlot
          session={session}
          computerName="Studio MacBook Pro"
          place="platform"
          interactions={inSession(...open)}
          permissions={open.flatMap(({ permission }) => permission ?? [])}
          bottomInset={0}
          onChanged={() => undefined}
        >
          <Text>{COMPOSER}</Text>
        </InteractionSlot>
      </NeedsYouStoreProvider>
    );
    const view = await render(slot(requests));
    return {
      store,
      approve,
      confirm,
      show: (...open: RequestFixture[]) => view.rerender(slot(open)),
    };
  }

  let time = 0;
  beforeEach(() => {
    time = 1_000_000;
    jest.spyOn(Date, "now").mockImplementation(() => time);
  });
  afterEach(() => jest.restoreAllMocks());

  const allowOnce = async () => {
    await fireEvent.press(screen.getByRole("button", { name: "Allow once" }));
    // The check and the call of the fixture computer end on later ticks.
    await act(() => new Promise<void>(resolve => setTimeout(resolve, 10)));
  };

  it("Should replace the composer while a request stops the agent, and return it after", async () => {
    const { approve, confirm, show } = await dock(command);
    expect(screen.queryByText(COMPOSER)).toBeNull();

    // This press was meant for the screen before the dock arrived.
    await allowOnce();
    expect(approve).not.toHaveBeenCalled();

    time += MOVED_CARDS_GUARD_MS;
    await allowOnce();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(approve).toHaveBeenCalledTimes(1);

    await show();
    expect(screen.getByText(COMPOSER)).toBeOnTheScreen();
    expect(screen.getByText("Allowed once")).toBeOnTheScreen();
  });

  it("Should keep the request that the person reads when another one arrives", async () => {
    const { show } = await dock(fileChange);
    expect(screen.getByText("Change a file")).toBeOnTheScreen();

    await show(command, fileChange);
    expect(screen.getByText("Change a file")).toBeOnTheScreen();
    expect(screen.queryByText("Run a command")).toBeNull();
    expect(screen.getByText("1/2")).toBeOnTheScreen();
  });

  it("Should keep the grouped form in the transcript after the queue loads and drafts change", async () => {
    const { store } = await dock(fixtureRequests.batch);
    await act(async () => {
      await store.load();
    });
    await fireEvent.changeText(screen.getByLabelText("Your answer"), "main");
    await fireEvent.press(screen.getByRole("button", { name: "Next" }));
    expect(screen.getByRole("radio", { name: "Yes" })).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole("button", { name: "Back" }));
    expect(screen.getByDisplayValue("main")).toBeOnTheScreen();
  });

  it("Should keep the composer under a question that does not stop the agent", async () => {
    const { interaction } = choices;
    await dock({ interaction: { ...interaction, mode: "nonblocking" } });
    expect(screen.getByText("Where should the Pix QR code go on small screens?")).toBeOnTheScreen();
    expect(screen.getByText(COMPOSER)).toBeOnTheScreen();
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
