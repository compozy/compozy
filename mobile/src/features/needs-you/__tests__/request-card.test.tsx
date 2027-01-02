import { ComputerApiError } from "@/data/api-error";
import type { HeldActionsApi } from "@/data/held-actions";
import { FIXTURE_NOW } from "@/data/fixtures";
import { uncertainMail, heldMailEntry } from "../held-story-entries";
import { LocaleProvider } from "@compozy/i18n/react";
import { act, fireEvent, render, renderHook, screen } from "@testing-library/react-native";
import { useState } from "react";
import { AccessibilityInfo, AppState, Dimensions, Text } from "react-native";

import { createFixtureNeedsYou } from "@/data/fixture-needs-you";
import {
  fixtureStudio,
  needsYouComputer,
  fixtureRequests,
  type RequestFixture,
} from "@/data/needs-you-fixtures";
import { InteractionSlot } from "@/features/sessions/transcript/interaction-slot";

import { NeedsYouStoreProvider, useRequest, useRequestEnded } from "../needs-you-context";
import { MOVED_CARDS_GUARD_MS, NeedsYouStore } from "../needs-you-store";
import { RequestScreen } from "../request-screen";
import { RequestCard, RequestDock, type RequestCardProps } from "../request-card";
import { answeredHere, storyEntry } from "../story-entries";

jest.mock("react-native-keyboard-controller", () => {
  const { KeyboardAvoidingView, ScrollView } =
    jest.requireActual<typeof import("react-native")>("react-native");
  return { KeyboardAvoidingView, KeyboardAwareScrollView: ScrollView };
});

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

  function dock(...requests: RequestFixture[]) {
    return renderDock(requests);
  }

  async function renderDock(
    requests: RequestFixture[],
    held?: HeldActionsApi,
    locale: "en" | "pt-BR" = "en"
  ) {
    const confirm = jest.fn(async () => true);
    const deviceId = "dev_phone";
    const api = createFixtureNeedsYou([], { deviceId, latencyMs: 0 });
    if (held) {
      const entry = heldMailEntry({ expires_at: null });
      const computer = needsYouComputer(fixtureStudio, { interaction: entry.item.interaction });
      api.held = held;
      if (!entry.held) throw new Error("The fixture needs a held action.");
      const actions = new Map([[entry.item.key, entry.held]]);
      api.list = async () => [{ ...computer, held: actions }];
    }
    api.canAnswerSet = computerId => computerId === session.computerId;
    const approve = jest.spyOn(api, "approve");
    const store = new NeedsYouStore({ api, selfDeviceId: deviceId });
    const slot = (open: readonly RequestFixture[]) => (
      <LocaleProvider locale={locale}>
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
      </LocaleProvider>
    );
    const view = await render(slot(requests));
    return {
      store,
      api,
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

  it.each([
    ["en", "Request 1 of 2"],
    ["pt-BR", "Solicitação 1 de 2"],
  ] as const)(
    "Should announce the position of a held dock request in %s",
    async (locale, label) => {
      await render(
        <LocaleProvider locale={locale}>
          <RequestDock entry={heldMailEntry({ expires_at: null })} place="platform" count="1/2" />
        </LocaleProvider>
      );
      expect(screen.getByLabelText(label)).toHaveTextContent("1/2");
      expect(screen.getByText("platform")).toBeOnTheScreen();
    }
  );

  it("Should show the remote decision once after a successful list omits the docked approval", async () => {
    const read = jest.fn(async () => ({ approval: { approval_status: "approved", edited: true } }));
    const { api, store } = await renderDock([], { list: async () => [], read, resolve: jest.fn() });
    expect(await screen.findByRole("button", { name: "Approve" })).toBeOnTheScreen();
    api.list = async () => [{ ...needsYouComputer(fixtureStudio), stale: true }];
    await act(async () => store.refresh());
    expect(read).not.toHaveBeenCalled();
    api.list = async () => [needsYouComputer(fixtureStudio)];
    await act(async () => store.refresh());
    expect(await screen.findByText("Approved with changes on another device.")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(read).toHaveBeenCalledTimes(1);
    expect(read).toHaveBeenCalledWith(expect.objectContaining({ requestId: "apr_mail" }));
  });

  it("Should guard a new held request and keep the failure in the session until dismissal", async () => {
    const resolve = jest.fn(async () => {
      throw new ComputerApiError({ status: 409, code: "approval_no_longer_valid" });
    });
    await renderDock([], { list: async () => [], read: jest.fn(), resolve });
    const approve = await screen.findByRole("button", { name: "Approve" });
    expect(screen.getByText(/platform/)).toBeOnTheScreen();
    expect(screen.getByText("Send a status report")).toHaveProp(
      "accessibilityLiveRegion",
      "assertive"
    );
    await fireEvent.press(approve);
    expect(resolve).not.toHaveBeenCalled();
    time += MOVED_CARDS_GUARD_MS;
    await fireEvent.press(approve);
    const failure = "A rule changed. This action did not run.";
    expect(await screen.findByText(failure)).toBeOnTheScreen();
    expect(screen.queryByText("Answered on another device.")).toBeNull();
    await fireEvent.press(screen.getByRole("button", { name: "Dismiss result" }));
    expect(screen.queryByText(failure)).toBeNull();
  });

  it("Should keep delivery choices when the phone cancels the biometric check offline", async () => {
    const operation = uncertainMail.held?.operation;
    if (!operation) throw new Error("The fixture needs an operation.");
    const resolve = jest.fn();
    const { store, api, confirm } = await renderDock([], {
      list: async () => [],
      read: jest.fn(),
      resolve,
    });
    api.list = async () => [needsYouComputer({ ...fixtureStudio, online: false })];
    await act(async () => {
      store.finishHeld(heldMailEntry(), { operation });
      await store.refresh();
    });
    confirm.mockResolvedValueOnce(false);
    time += MOVED_CARDS_GUARD_MS;
    await fireEvent.press(screen.getByRole("button", { name: "It was sent" }));
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(resolve).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "It was not sent" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(store.getSnapshot().count).toBe(1);
  });

  it("Should keep uncertain actions in the queue and show the Portuguese outcome", async () => {
    const operation = uncertainMail.held?.operation;
    if (!operation) throw new Error("The fixture needs an operation.");
    const { store } = await renderDock(
      [],
      { list: async () => [], read: jest.fn(), resolve: jest.fn() },
      "pt-BR"
    );
    const entry = heldMailEntry();
    await act(async () => {
      store.finishHeld(entry, { operation });
      store.dismissSettled();
    });
    expect(store.getSnapshot().count).toBe(1);
    expect(screen.getByRole("button", { name: "Não foi enviado" })).toBeOnTheScreen();
    await act(async () =>
      store.finishHeld(entry, { operation: { ...operation, state: "resolved", sent: false } })
    );
    expect(screen.getByText("Não foi enviado")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Não foi enviado" })).toBeNull();
    expect(store.getSnapshot().count).toBe(0);
  });

  it("Should show a Portuguese denial receipt in the session", async () => {
    await renderDock(
      [],
      {
        list: async () => [],
        read: jest.fn(),
        resolve: async () => ({ approval: { approval_status: "denied" } }),
      },
      "pt-BR"
    );
    await screen.findByRole("button", { name: "Negar" });
    time += MOVED_CARDS_GUARD_MS;
    for (let i = 0; i < 2; i++)
      await fireEvent.press(screen.getByRole("button", { name: "Negar" }));
    expect(await screen.findByText("Negada.")).toBeOnTheScreen();
    expect(screen.queryByText(/denied/i)).toBeNull();
  });

  it("Should keep polling in the dock across queue updates and show a late failure", async () => {
    jest.useFakeTimers();
    const app = jest.replaceProperty(AppState, "currentState", "active");
    try {
      const read = jest.fn(async () => ({
        approval: { approval_status: "approved", execution_status: "failed" },
      }));
      const { store } = await renderDock([], { list: async () => [], read, resolve: jest.fn() });
      await act(async () =>
        store.finishHeld(heldMailEntry(), {
          approval: { approval_status: "approved", execution_status: "dispatching" },
        })
      );
      expect(screen.getByText("Approved. Sending…")).toBeOnTheScreen();
      await act(async () => void (await jest.advanceTimersByTimeAsync(1000)));
      await act(async () => store.load());
      await act(async () => void (await jest.advanceTimersByTimeAsync(1000)));
      expect(read).toHaveBeenCalledTimes(1);
      expect(screen.getByText("The action failed.")).toBeOnTheScreen();
    } finally {
      app.restore();
      jest.useRealTimers();
    }
  });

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

  it.each([
    ["one question", choices],
    ["a group of questions", fixtureRequests.batch],
  ])("Should keep the composer under %s from before a restart", async (_name, request) => {
    const { store } = await dock({ interaction: { ...request.interaction, status: "orphaned" } });
    await act(async () => {
      await store.load();
    });
    expect(screen.getByText("Asked before a restart")).toBeOnTheScreen();
    expect(screen.getByText(COMPOSER)).toBeOnTheScreen();
  });

  it("Should keep the composer under a question that does not stop the agent", async () => {
    const { interaction } = choices;
    await dock({ interaction: { ...interaction, mode: "nonblocking" } });
    expect(screen.getByText("Where should the Pix QR code go on small screens?")).toBeOnTheScreen();
    expect(screen.getByText(COMPOSER)).toBeOnTheScreen();
  });
});

function OpenMailRequest() {
  const { lookup } = useRequest({
    computerId: fixtureStudio.id,
    workspaceId: "ws_northstar",
    sessionId: "sess_flaky",
    requestId: "apr_mail",
  });
  return <RequestScreen lookup={lookup} startEditing now={FIXTURE_NOW} />;
}

describe("Held actions", () => {
  const press = (name: string) => fireEvent.press(screen.getByRole("button", { name }));
  async function card(
    held: HeldActionsApi,
    confirm = async () => true,
    locale: "en" | "pt-BR" = "en"
  ) {
    const api = createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 });
    const store = new NeedsYouStore({ api: { ...api, held }, selfDeviceId: "phone" });
    await render(
      <LocaleProvider locale={locale}>
        <NeedsYouStoreProvider store={store} confirm={confirm}>
          <RequestCard entry={heldMailEntry()} now={FIXTURE_NOW} />
        </NeedsYouStoreProvider>
      </LocaleProvider>
    );
  }
  const completed = {
    approval: { approval_status: "approved", execution_status: "completed", result: "mail-442" },
  };
  const api = (resolve: HeldActionsApi["resolve"]): HeldActionsApi => ({
    list: async () => [],
    resolve,
    read: async () => ({ approval: { ...completed.approval, edited: true } }),
  });

  it("Should poll a dispatch only in the foreground and stop when the card unmounts", async () => {
    jest.useFakeTimers();
    const app = jest.replaceProperty(AppState, "currentState", "background");
    try {
      const dispatch = {
        approval: { approval_status: "approved", execution_status: "dispatching" },
      };
      const read = jest.fn(async () => dispatch);
      const store = new NeedsYouStore({
        api: {
          ...createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 }),
          held: { ...api(async () => completed), read },
        },
        selfDeviceId: "phone",
      });
      const view = await render(
        <NeedsYouStoreProvider store={store} confirm={async () => true}>
          <RequestCard entry={heldMailEntry(dispatch.approval)} now={FIXTURE_NOW} />
        </NeedsYouStoreProvider>
      );
      const tick = () => act(async () => void (await jest.advanceTimersByTimeAsync(2000)));
      await tick();
      expect(read).not.toHaveBeenCalled();
      app.replaceValue("active");
      await tick();
      expect(read).toHaveBeenCalledTimes(1);
      await view.unmount();
      await tick();
      expect(read).toHaveBeenCalledTimes(1);
    } finally {
      app.restore();
      jest.useRealTimers();
    }
  });

  it("Should show seconds for short waits and the actual expiry for timeouts", async () => {
    const expiry = new Date(+FIXTURE_NOW + 30000);
    const entry = heldMailEntry({
      requested_at: new Date(+FIXTURE_NOW - 30000).toISOString(),
      expires_at: expiry.toISOString(),
    });
    const view = await render(<RequestCard entry={entry} now={FIXTURE_NOW} />);
    expect(screen.getByText("Waiting 30s · expires in 30s")).toBeOnTheScreen();
    await view.rerender(<RequestCard entry={entry} now={expiry} />);
    expect(
      screen.getByText(
        "Expired " + expiry.toLocaleString("en", { dateStyle: "medium", timeStyle: "short" })
      )
    ).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it.each([
    ["en", false, "Already approved.", undefined],
    ["en", true, "Already approved with changes.", undefined],
    ["pt-BR", false, "Já aprovada.", undefined],
    ["pt-BR", true, "Já aprovada com mudanças.", undefined],
    ["en", true, "Already approved with changes.", "completed"],
    ["pt-BR", true, "Já aprovada com mudanças.", "completed"],
  ] as const)(
    "Should show a prior approval from a link in %s (edited %s, receipt %s, status %s)",
    async (locale, edited, receipt, execution_status) => {
      const entry = heldMailEntry({
        approval_status: "approved",
        decided_by: "human",
        edited,
        execution_status,
      });
      const api = createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 });
      api.read = async () => ({
        held: entry.held,
        read: { status: "approved", resolved_by: "human", kind: "approval" },
        interaction: entry.item.interaction,
        computerName: entry.item.computerName,
        permission: null,
        session: null,
      });
      const store = new NeedsYouStore({ api, selfDeviceId: "phone" });
      const lookup = await store.lookUp({
        computerId: entry.item.computerId,
        workspaceId: "ws_northstar",
        sessionId: entry.item.interaction.session_id,
        requestId: "apr_mail",
      });
      await render(
        <LocaleProvider locale={locale}>
          <RequestScreen lookup={lookup} now={FIXTURE_NOW} />
        </LocaleProvider>
      );
      expect(screen.getByText(receipt)).toBeOnTheScreen();
      expect(screen.queryByText(/another device|outro dispositivo/)).toBeNull();
      expect(screen.queryByRole("button", { name: /^(Approve|Aprovar)$/ })).toBeNull();
    }
  );

  it("Should approve only the displayed recipient edits after biometric confirmation", async () => {
    const resolve = jest.fn(async () => completed);
    const confirm = jest.fn(async () => true);
    await card(api(resolve), confirm);
    await press("Edit");
    expect(screen.getByLabelText("To").props.keyboardType).toBe("email-address");
    await fireEvent.changeText(screen.getByLabelText("To"), "jo@example.org, max@example.org, ");
    await press("Approve this version");
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(resolve).toHaveBeenCalledWith(
      expect.objectContaining({ requestId: "apr_mail" }),
      expect.anything(),
      { decision: "approved", edits: { "/to": ["jo@example.org", "max@example.org"] } }
    );
    expect(await screen.findByText("mail-442")).toBeOnTheScreen();
  });
  it("Should treat a changed rule as a final result for a link and its notification", async () => {
    const source = createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 });
    source.read = async () => {
      throw new ComputerApiError({ status: 409, code: "approval_no_longer_valid" });
    };
    const store = new NeedsYouStore({ api: source, selfDeviceId: "phone" });
    const target = {
      computerId: "cmp_studio",
      workspaceId: "",
      sessionId: "sess_flaky",
      requestId: "apr_mail",
    };
    const lookup = await store.lookUp(target);
    const { result } = await renderHook(() => useRequestEnded(), {
      wrapper: ({ children }) => (
        <NeedsYouStoreProvider store={store} confirm={async () => true}>
          {children}
        </NeedsYouStoreProvider>
      ),
    });
    expect(await result.current(target)).toBe(true);
    await render(<RequestScreen lookup={lookup} onRetry={jest.fn()} />);
    expect(screen.getByText("A rule changed. This action did not run.")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it("Should show a rule change when the read after a conflict returns it", async () => {
    await card({
      ...api(async () => {
        throw new ComputerApiError({
          status: 409,
          code: "approval_terminal",
          terminalApproval: { approval_status: "approved" },
        });
      }),
      read: async () => {
        throw new ComputerApiError({ status: 409, code: "approval_no_longer_valid" });
      },
    });
    await press("Approve");
    expect(await screen.findByText("A rule changed. This action did not run.")).toBeOnTheScreen();
    expect(screen.queryByText(/another device/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it.each([
    {
      locale: "en" as const,
      edit: "Edit",
      approve: "Approve this version",
      message: "Remove credentials from the request.",
    },
    {
      locale: "pt-BR" as const,
      edit: "Editar",
      approve: "Aprovar esta versão",
      message: "Remova as credenciais do pedido.",
    },
  ])(
    "Should explain a refused credential and keep the draft in $locale",
    async ({ locale, edit, approve, message }) => {
      await card(
        api(async () => {
          throw new ComputerApiError({ status: 400, code: "cannot_defer_secrets" });
        }),
        undefined,
        locale
      );
      await press(edit);
      await fireEvent.changeText(
        screen.getByDisplayValue("The release is ready."),
        "Keep this draft"
      );
      await press(approve);
      expect(await screen.findByText(message)).toBeOnTheScreen();
      expect(screen.getByDisplayValue("Keep this draft")).toBeOnTheScreen();
      expect(screen.getByRole("button", { name: approve })).toBeEnabled();
    }
  );

  it("Should show the winning answer and remove all decisions on conflict", async () => {
    await card(
      api(async () => {
        throw new ComputerApiError({ status: 409 });
      })
    );
    await press("Edit");
    expect(screen.getByRole("button", { name: "Approve this version" })).toBeDisabled();
    await fireEvent.changeText(screen.getByLabelText("Message"), "Ready for review");
    await press("Approve this version");
    expect(await screen.findByText("Approved with changes on another device.")).toBeOnTheScreen();
    expect(screen.queryByText("Approve")).toBeNull();
    expect(screen.queryByText("Approve this version")).toBeNull();
  });
  it("Should allow resolution when a conflict returns an uncertain operation", async () => {
    const operation = uncertainMail.held?.operation;
    if (!operation) throw new Error("The test needs an operation.");
    const resolve = jest.fn(async () => {
      throw new ComputerApiError({ status: 409 });
    });
    await card({ ...api(resolve), read: async () => ({ operation }) });
    await press("Approve");
    expect(await screen.findByRole("button", { name: "It was sent" })).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "It was not sent" })).toBeOnTheScreen();
    expect(screen.queryByText("Answered on another device.")).toBeNull();
  });

  it.each([409, 503])("Should retain pending edits after a %i refusal", async status => {
    await card({
      ...api(async () => {
        throw new ComputerApiError({ status });
      }),
      read: async () => ({ approval: { approval_status: "pending" } }),
    });
    await press("Edit");
    await fireEvent.changeText(screen.getByLabelText("Message"), "Keep this draft");
    await press("Approve this version");
    expect(await screen.findByText(/did not accept the answer/)).toBeOnTheScreen();
    expect(screen.getByDisplayValue("Keep this draft")).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "Approve this version" })).toBeEnabled();
  });

  it("Should recover a lost acknowledgement without a second send", async () => {
    const resolve = jest.fn(async () => {
      throw new ComputerApiError({ status: 0 });
    });
    await card(api(resolve));
    await press("Approve");
    expect(await screen.findByText("Completed.")).toBeOnTheScreen();
    expect(screen.queryByText(/another device/)).toBeNull();
    expect(resolve).toHaveBeenCalledTimes(1);
  });

  it("Should return screen reader focus after discarding changes", async () => {
    const announce = jest
      .spyOn(AccessibilityInfo, "sendAccessibilityEvent")
      .mockImplementation(() => {});
    try {
      await card(api(async () => completed));
      await press("Edit");
      await press("Discard changes");
      const currentTarget = { focus: jest.fn() };
      await fireEvent(screen.getByRole("button", { name: "Edit" }), "layout", { currentTarget });
      expect(currentTarget.focus).toHaveBeenCalledTimes(1);
      expect(announce).toHaveBeenCalledWith(currentTarget, "focus");
    } finally {
      announce.mockRestore();
    }
  });

  it("Should report an unconfirmed decision when the reply and the status read both fail", async () => {
    const offline = jest.fn(async () => {
      throw new ComputerApiError({ status: 0 });
    });
    await card({ ...api(offline), read: offline });
    await press("Approve");
    expect(await screen.findByText(/could not confirm your decision/)).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
    expect(offline).toHaveBeenCalledTimes(2);
  });

  it("Should retain an offline draft without a second send", async () => {
    const resolve = jest.fn(async () => {
      throw new ComputerApiError({ status: 0 });
    });
    await card({
      ...api(resolve),
      read: async () => ({ approval: { approval_status: "pending" } }),
    });
    await press("Edit");
    await fireEvent.changeText(screen.getByLabelText("Message"), "Keep this draft");
    await press("Approve this version");
    expect(await screen.findByText("Not sent. Try again")).toBeOnTheScreen();
    expect(screen.getByDisplayValue("Keep this draft")).toBeOnTheScreen();
    expect(resolve).toHaveBeenCalledTimes(1);
  });
  it("Should label fixed fields without making them editable or shortening nested paths", async () => {
    const entry = heldMailEntry({
      input: {
        to: ["ana@example.org"],
        subject: "Launch date",
        draft: { body: "We plan to launch on January 15.", "reply/to": "team@example.org" },
        cc: ["cc@example.org"],
        replyTo: "ana@example.org",
        email_subject: "Release",
      },
      editable: [
        { path: "/to", label: "To", kind: "email_list" },
        { path: "/draft/body", label: "Message", kind: "multiline" },
      ],
    });
    await render(<RequestCard entry={entry} now={FIXTURE_NOW} />);
    for (const label of [
      "To",
      "Subject",
      "Message",
      "/draft/reply~1to",
      "Reply to",
      "Email subject",
    ]) {
      expect(screen.getByText(label)).toBeOnTheScreen();
    }
    await press("Edit");
    expect(screen.getByLabelText("To")).toHaveProp("value", "ana@example.org");
    expect(screen.getByLabelText("Message")).toHaveProp(
      "value",
      "We plan to launch on January 15."
    );
    expect(screen.queryByText("/cc/0")).toBeNull();
    expect(screen.getByText(/cc@example.org/)).toBeOnTheScreen();
    expect(screen.queryByLabelText("Subject")).toBeNull();
    expect(screen.getByText("Launch date")).toBeOnTheScreen();
    expect(screen.getByText("team@example.org")).toBeOnTheScreen();
  });

  it("Should offer no edit for a tool without declared fields", async () => {
    await render(<RequestCard entry={heldMailEntry({ editable: [] })} now={FIXTURE_NOW} />);
    expect(screen.queryByText("Edit")).toBeNull();
    expect(screen.getByText(/other@example.org/)).toBeOnTheScreen();
  });
  it("Should keep a decision local when the biometric prompt is canceled", async () => {
    const resolve = jest.fn(async () => completed);
    await card(api(resolve), async () => false);
    await press("Approve");
    expect(resolve).not.toHaveBeenCalled();
  });

  it("Should hide the action while the app lock covers the screen", async () => {
    const store = new NeedsYouStore({
      api: createFixtureNeedsYou([], { deviceId: "phone" }),
      selfDeviceId: "phone",
    });
    await render(
      <NeedsYouStoreProvider store={store} confirm={async () => true} contentVisible={false}>
        <RequestCard entry={heldMailEntry()} now={FIXTURE_NOW} />
      </NeedsYouStoreProvider>
    );
    expect(screen.queryByText("other@example.org")).toBeNull();
    expect(screen.queryByText("Approve")).toBeNull();
  });
  it("Should show a held terminal command without the JSON wrapper", async () => {
    const entry = heldMailEntry({
      tool_id: "compozy__terminal_exec",
      editable: [],
      input: { command: "git push origin changes" },
    });
    await render(<RequestCard entry={entry} now={FIXTURE_NOW} />);
    expect(screen.getByText("git push origin changes")).toBeOnTheScreen();
  });

  it("Should show the command line and retain additional terminal options", async () => {
    const entry = heldMailEntry({
      tool_id: "compozy__terminal_exec",
      editable: [],
      input: { command: "git", args: ["push", "origin", "changes"], cwd: "/work/site" },
    });
    await render(<RequestCard entry={entry} now={FIXTURE_NOW} />);
    const command = screen.getByText(/^git push origin changes/);
    expect(command).toHaveTextContent(
      `git push origin changes
{
  "cwd": "/work/site"
}`,
      { normalizer: text => text }
    );
    expect(screen.queryByText(/"command"/)).toBeNull();
  });

  it("Should keep malformed terminal arguments visible", async () => {
    const entry = heldMailEntry({
      tool_id: "compozy__terminal_exec",
      editable: [],
      input: { command: "git", args: ["push", { force: true }] },
    });
    await render(<RequestCard entry={entry} now={FIXTURE_NOW} />);
    expect(screen.getByText(/"force": true/)).toHaveTextContent(
      `{
  "command": "git",
  "args": [
    "push",
    {
      "force": true
    }
  ]
}`,
      { normalizer: text => text }
    );
  });

  it("Should name the uncertain tool in Portuguese", async () => {
    await render(
      <LocaleProvider locale="pt-BR">
        <RequestCard entry={uncertainMail} now={FIXTURE_NOW} />
      </LocaleProvider>
    );
    expect(screen.getByText("Usar send (Mail)")).toBeOnTheScreen();
    expect(screen.queryByText("mcp__mail__send")).toBeNull();
  });

  it("Should keep the open draft and error across disconnection and reconnection", async () => {
    const entry = heldMailEntry();
    if (!entry.held) throw new Error("The fixture needs a held action.");
    const online = {
      ...needsYouComputer(fixtureStudio, { interaction: entry.item.interaction }),
      held: new Map([[entry.item.key, entry.held]]),
    };
    const source = createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 });
    source.list = async () => [online];
    const offline = jest.fn(async () => {
      throw new ComputerApiError({ status: 0 });
    });
    source.held = { ...api(offline), read: offline };
    source.read = offline;
    let time = 100000;
    const store = new NeedsYouStore({ api: source, selfDeviceId: "phone", now: () => time });
    await store.load();
    await render(
      <NeedsYouStoreProvider store={store} confirm={async () => true}>
        <OpenMailRequest />
      </NeedsYouStoreProvider>
    );
    await fireEvent.changeText(
      screen.getByDisplayValue("The release is ready."),
      "Keep this draft"
    );
    source.list = async () => [needsYouComputer({ ...fixtureStudio, online: false })];
    await act(async () => store.refresh());
    expect(screen.getByDisplayValue("Keep this draft")).toBeOnTheScreen();
    time += MOVED_CARDS_GUARD_MS;
    await press("Approve this version");
    expect(await screen.findByText(/could not confirm your decision/)).toBeOnTheScreen();
    await act(async () => store.refresh());
    expect(screen.getByDisplayValue("Keep this draft")).toBeOnTheScreen();
    source.list = async () => [online];
    await act(async () => store.refresh());
    expect(screen.getByDisplayValue("Keep this draft")).toBeOnTheScreen();
    expect(offline).toHaveBeenCalledTimes(2);
  });

  it("Should close the controls without inferring delivery when another device resolved first", async () => {
    const resolve = jest.fn(async () => {
      throw new ComputerApiError({ status: 409, code: "operation_not_uncertain" });
    });
    const store = new NeedsYouStore({
      api: {
        ...createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 }),
        held: api(resolve),
      },
      selfDeviceId: "phone",
    });
    await render(
      <NeedsYouStoreProvider store={store} confirm={async () => true}>
        <RequestCard entry={uncertainMail} now={FIXTURE_NOW} />
      </NeedsYouStoreProvider>
    );
    await press("It was sent");
    expect(await screen.findByText("This request is no longer available.")).toBeOnTheScreen();
    expect(screen.queryByText("It was sent")).toBeNull();
    expect(screen.queryByText("It was not sent")).toBeNull();
    expect(store.getSnapshot().count).toBe(0);
    expect(resolve).toHaveBeenCalledTimes(1);
  });

  it("Should resolve an uncertain send without another approval", async () => {
    const operation = uncertainMail.held?.operation;
    if (!operation) throw new Error("The test needs an operation.");
    const resolve = jest.fn(async () => ({
      operation: { ...operation, state: "resolved", sent: false },
    }));
    const store = new NeedsYouStore({
      api: {
        ...createFixtureNeedsYou([], { deviceId: "phone", latencyMs: 0 }),
        held: api(resolve),
      },
      selfDeviceId: "phone",
    });
    await render(
      <NeedsYouStoreProvider store={store} confirm={async () => true}>
        <RequestCard entry={uncertainMail} now={FIXTURE_NOW} />
      </NeedsYouStoreProvider>
    );
    expect(screen.getByText("Use send (Mail)")).toBeOnTheScreen();
    await press("It was not sent");
    expect(resolve).toHaveBeenCalledWith(
      expect.objectContaining({ requestId: operation.id }),
      { operation },
      { sent: false }
    );
    expect(screen.queryByRole("button", { name: "It was sent" })).toBeNull();
  });
});
