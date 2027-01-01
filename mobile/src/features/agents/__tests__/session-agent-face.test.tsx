// Invariant: every screen shows the face that the agent saved in its own project and computer,
// from one read for each visible project, and a missing answer never removes a face. `AgentFace`
// owns the drawing.
import type { AgentAppearance } from "@compozy/client-core/identity";
import { act, render, screen } from "@testing-library/react-native";
import { AppState, type AppStateStatus, type NativeEventSubscription } from "react-native";

import { ComputerApiError } from "@/data/api-error";
import type { CompozyDataSource } from "@/data/data-source";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureComputersByStatus } from "@/data/fixtures";
import { createMemoryStore } from "@/data/key-value-store";
import type { SessionOptions } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import type { ComputersListState } from "../../computers/computers-list";
import { AgentFacesStore } from "../agent-faces-store";
import { SessionAgentFace } from "../session-agent-face";

const { online, offline } = fixtureComputersByStatus;
const STUDIO = online.computer.id;
const HOME = offline.computer.id;
const PLATFORM = "ws_platform";
const STORE = "ws_storefront";
const studioOffline: ComputerSnapshot = {
  ...online,
  computer: { ...online.computer, online: false },
};

const emoji = (value: string): AgentAppearance => ({ version: 1, avatar: "emoji", emoji: value });

/** Each call makes new objects, as each answer of a computer does. */
const answer = (faces: Record<string, string>): SessionOptions => ({
  projects: [],
  agents: Object.entries(faces).map(([name, value]) => ({
    name,
    displayName: name,
    appearance: emoji(value),
    provider: null,
    model: null,
    reasoningEffort: null,
    isDefault: false,
  })),
});

let changeAppState: (state: AppStateStatus) => void;

beforeEach(() => {
  jest.spyOn(AppState, "addEventListener").mockImplementation((_type, listener) => {
    changeAppState = listener as (state: AppStateStatus) => void;
    return { remove: () => undefined } as unknown as NativeEventSubscription;
  });
});

afterEach(() => jest.restoreAllMocks());

/** Lets the answer of a read reach the store. */
const settle = () => new Promise(resolve => setTimeout(resolve, 0));

function setup(storage = createMemoryStore()) {
  let state: ComputersListState = { status: "loading" };
  const computerListeners = new Set<() => void>();
  const options = jest.fn(async (_computerId: string, _workspaceId?: string) =>
    answer({ analyst: "🦊", ledger: "📒" })
  );
  const store = new AgentFacesStore(
    { options },
    {
      getSnapshot: () => state,
      subscribe: listener => {
        computerListeners.add(listener);
        return () => computerListeners.delete(listener);
      },
    },
    storage
  );
  /** One update of the computers, as their poller sends every few seconds. */
  const update = async (...snapshots: ComputerSnapshot[]) => {
    state = { status: "ready", snapshots };
    for (const listener of computerListeners) listener();
    await settle();
  };
  /** One visible face of a project. */
  const show = (computerId: string, workspaceId = PLATFORM, agentName?: string) =>
    store.watch(computerId, workspaceId, () => undefined, agentName);
  const face = (agentName: string, workspaceId = PLATFORM) =>
    store.appearance(STUDIO, workspaceId, agentName);
  return { store, options, update, show, face };
}

describe("AgentFacesStore", () => {
  it("Should read each visible project once and keep projects and computers apart", async () => {
    const { store, options, update, show, face } = setup();
    options.mockImplementation(async (_computerId, workspaceId) =>
      answer({ analyst: workspaceId === STORE ? "🐙" : "🦊" })
    );
    show(STUDIO);
    show(STUDIO);
    show(STUDIO, STORE);
    show(HOME);
    await update(online, offline);
    await update(online, offline);

    expect(options.mock.calls).toEqual([
      [STUDIO, PLATFORM],
      [STUDIO, STORE],
    ]);
    expect(face("analyst")).toEqual(emoji("🦊"));
    expect(face("analyst", STORE)).toEqual(emoji("🐙"));
    expect(face("nobody")).toBeNull();
    expect(store.appearance(HOME, PLATFORM, "analyst")).toBeNull();
  });

  it("Should read a project when its first face shows, and not while none does", async () => {
    const { options, update, show, face } = setup();
    show(STUDIO);
    const hide = show(STUDIO, STORE);
    await update(online);
    hide();
    options.mockClear();

    changeAppState("active");
    await update(online);
    expect(options.mock.calls).toEqual([[STUDIO, PLATFORM]]);
    expect(face("analyst", STORE)).toEqual(emoji("🦊"));

    show(STUDIO, STORE);
    show(STUDIO, "ws_docs");
    await settle();
    expect(options.mock.calls.slice(1)).toEqual([
      [STUDIO, STORE],
      [STUDIO, "ws_docs"],
    ]);
  });

  it("Should ask one computer for two projects at a time", async () => {
    const { options, update, show } = setup();
    const answers: (() => void)[] = [];
    options.mockImplementation(
      () => new Promise(resolve => answers.push(() => resolve(answer({ analyst: "🦊" }))))
    );
    const projects = ["ws_1", "ws_2", "ws_3", "ws_4"];
    const hides = projects.map(project => show(STUDIO, project));
    await update(online);
    expect(options).toHaveBeenCalledTimes(2);

    // The row of the third project scrolled away before its turn.
    hides[2]!();
    answers[0]!();
    await settle();
    expect(options.mock.calls.map(([, project]) => project)).toEqual(["ws_1", "ws_2", "ws_4"]);
  });

  it("Should keep the faces while the computer is offline and read them again after", async () => {
    const { options, update, show, face } = setup();
    show(STUDIO);
    await update(online);
    await update(studioOffline);
    expect(face("analyst")).toEqual(emoji("🦊"));

    options.mockResolvedValue(answer({ analyst: "🐙", ledger: "📒" }));
    await update(online);
    expect(options).toHaveBeenCalledTimes(2);
    expect(face("analyst")).toEqual(emoji("🐙"));
  });

  it("Should keep the object of an agent that did not change", async () => {
    const { options, update, show, face } = setup();
    show(STUDIO);
    await update(online);
    const ledger = face("ledger");

    options.mockResolvedValue(answer({ analyst: "🐙", ledger: "📒" }));
    changeAppState("active");
    await update(online);
    expect(face("analyst")).toEqual(emoji("🐙"));
    expect(face("ledger")).toBe(ledger);
  });

  it("Should ask again after no answer, but not after a refusal", async () => {
    const { options, update, show, face } = setup();
    show(STUDIO);
    options.mockRejectedValueOnce(new ComputerApiError({ status: 0 }));
    await update(online);
    expect(options).toHaveBeenCalledTimes(1);
    expect(face("analyst")).toBeNull();
    await update(online);
    expect(face("analyst")).toEqual(emoji("🦊"));

    options.mockRejectedValueOnce(new ComputerApiError({ status: 403 }));
    changeAppState("active");
    await update(online);
    await update(online);
    expect(options).toHaveBeenCalledTimes(3);
    expect(face("analyst")).toEqual(emoji("🦊"));
  });

  it("Should keep the name and the face of a shown agent after a restart without the computer", async () => {
    const storage = createMemoryStore();
    const first = setup(storage);
    const { agents, projects } = answer({ analyst: "🦊", ledger: "📒", guard: "🛡️" });
    const named = agents.map(agent =>
      agent.name === "guard" ? { ...agent, displayName: "Night guard" } : agent
    );
    first.options.mockResolvedValue({ projects, agents: named });
    first.show(STUDIO, PLATFORM, "guard");
    await first.update(online);
    first.show(STUDIO, PLATFORM, "analyst");

    const next = setup(storage);
    next.show(STUDIO, PLATFORM, "guard");
    await next.update(studioOffline);
    expect(next.options).not.toHaveBeenCalled();
    expect(next.store.displayName(STUDIO, PLATFORM, "guard")).toBe("Night guard");
    expect(next.face("guard")).toMatchObject(emoji("🛡️"));
    expect(next.face("analyst")).toMatchObject(emoji("🦊"));
    // A name that only repeats the slug is no name, and an agent without a row is not saved.
    expect(next.store.displayName(STUDIO, PLATFORM, "analyst")).toBeNull();
    expect(next.face("ledger")).toBeNull();
  });

  it("Should not save the agents of an account again after its data is deleted", async () => {
    const storage = createMemoryStore();
    const first = setup(storage);
    first.show(STUDIO, PLATFORM, "analyst");
    first.show(STUDIO, STORE, "ledger");
    await first.update(online);

    // This run loads both projects from the storage and shows one of them.
    const { store, options, update, show, face } = setup(storage);
    let send: (options: SessionOptions) => void = () => undefined;
    options.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          send = resolve;
        })
    );
    show(STUDIO, PLATFORM, "analyst");
    await update(online);
    expect(face("analyst")).toMatchObject(emoji("🦊"));

    store.reset();
    const set = jest.spyOn(storage, "set");
    expect(face("analyst")).toBeNull();
    send(answer({ analyst: "🦊" }));
    await settle();
    expect(set).not.toHaveBeenCalled();
    expect(face("analyst")).toBeNull();

    // The next account reads its own agents, and only these go to the storage.
    options.mockResolvedValue(answer({ analyst: "🐙" }));
    await update(online);
    expect(face("analyst")).toMatchObject(emoji("🐙"));
    const next = setup(storage);
    expect(next.face("analyst")).toMatchObject(emoji("🐙"));
    expect(next.face("ledger", STORE)).toBeNull();
  });

  it("Should forget the faces of a computer that left the account", async () => {
    const { update, show, face } = setup();
    const hide = show(STUDIO);
    await update(online);
    hide();
    // The last screen left, but the next one can show the same faces at once.
    expect(face("analyst")).toEqual(emoji("🦊"));

    show(STUDIO);
    await update(offline);
    expect(face("analyst")).toBeNull();
  });
});

describe("SessionAgentFace", () => {
  const analyst = {
    computerId: STUDIO,
    workspaceId: PLATFORM,
    agentName: "analyst",
    size: 24,
  } as const;

  it("Should draw the face of the name first and the saved one after the answer", async () => {
    let send: (options: SessionOptions) => void = () => undefined;
    const fixture = createFixtureDataSource({ latencyMs: 0 });
    const options = jest.fn(
      () =>
        new Promise<SessionOptions>(resolve => {
          send = resolve;
        })
    );
    const source: CompozyDataSource = {
      ...fixture,
      computers: { ...fixture.computers, list: async () => [online, offline] },
      sessions: { ...fixture.sessions, options },
    };
    await render(
      <DataSourceProvider value={source}>
        <SessionAgentFace {...analyst} />
        <SessionAgentFace {...analyst} />
        <SessionAgentFace {...analyst} computerId={HOME} />
        <SessionAgentFace {...analyst} workspaceId="" />
      </DataSourceProvider>
    );
    await act(settle);
    expect(screen.getAllByRole("image", { name: "Analyst, Idle" })).toHaveLength(4);
    expect(screen.queryByText("🦊")).toBeNull();

    await act(async () => {
      send(answer({ analyst: "🦊" }));
      await settle();
    });
    expect(screen.getAllByText("🦊")).toHaveLength(2);
    expect(options).toHaveBeenCalledTimes(1);
  });

  it("Should draw a face without a data source", async () => {
    await render(<SessionAgentFace {...analyst} />);
    expect(screen.getByRole("image", { name: "Analyst, Idle" })).toBeTruthy();
  });
});
