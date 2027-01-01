// Invariant: the empty list explains the selected computer's state and keeps the filter removable.
import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen } from "@testing-library/react-native";

import { fixtureHomeSessions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus } from "@/data/fixtures";
import { createMemoryStore } from "@/data/key-value-store";
import type { ComputerSnapshot } from "@/data/types";

import {
  ALL_PROFILES,
  NO_FILTER,
  toggleFilter,
  type SessionListFilter,
} from "../session-list-filter";
import { selectedComputer, type ComputerSessions } from "../session-list-model";
import { SessionViewStore } from "../session-view-store";
import { SessionsList, type SessionsListProps } from "../sessions-list";

// The native gesture handler belongs to populated rows only.
jest.mock("react-native-gesture-handler/ReanimatedSwipeable", () => () => null);

const studio: ComputerSessions = {
  computer: fixtureComputersByStatus.online,
  sessions: fixtureStudioSessions,
  live: true,
  nextCursor: null,
};
const home: ComputerSessions = {
  computer: fixtureComputersByStatus.offline,
  sessions: fixtureHomeSessions,
  live: false,
  nextCursor: null,
};
const emptyHome = { ...home, sessions: [], loaded: false };
const onHome = toggleFilter(NO_FILTER, "computer", home.computer.computer.id);
const onStudio = toggleFilter(NO_FILTER, "computer", studio.computer.computer.id);
const project = toggleFilter(NO_FILTER, "project", "storefront");

async function renderSaved(
  computers: ComputerSessions[] | "loading",
  filter: SessionListFilter,
  snapshots: ComputerSnapshot[] = computers === "loading"
    ? []
    : computers.map(entry => entry.computer),
  shelfProps: Pick<SessionsListProps, "shelf" | "onShelfChange"> = {}
) {
  const storage = createMemoryStore();
  new SessionViewStore(storage).setFilter(filter);
  const list = new SessionViewStore(storage);
  const state =
    computers === "loading"
      ? { status: "loading" as const }
      : { status: "ready" as const, computers };
  const { blocked, preferredId } = selectedComputer(
    list.getFilter().facets.computer?.values[0],
    { status: "ready", snapshots },
    state
  );
  const props = {
    state,
    blockedComputer: blocked,
    filter: list.getFilter(),
    onFilterChange: list.setFilter,
    now: FIXTURE_NOW,
    ...shelfProps,
  };
  await render(
    <LocaleProvider locale="en">
      <SessionsList {...props} />
    </LocaleProvider>
  );
  return {
    preferredId,
    /** The filter after a restart. */
    saved: () => new SessionViewStore(storage).getFilter(),
    async clearFromStrip(name: string) {
      expect(screen.getByRole("button", { name: `Remove filter ${name}` })).toBeOnTheScreen();
      await fireEvent.press(screen.getByRole("button", { name: "Clear filters" }));
      expect(new SessionViewStore(storage).getFilter()).toEqual(NO_FILTER);
    },
    async switchLanguage(locale: "en" | "pt-BR" = "pt-BR") {
      await screen.rerender(
        <LocaleProvider locale={locale}>
          <SessionsList {...props} />
        </LocaleProvider>
      );
    },
  };
}

describe("empty session list", () => {
  it("Should show last contact when only the other computer has sessions", async () => {
    const list = await renderSaved([studio, emptyHome], onHome);
    expect(screen.getByRole("header", { name: "Home iMac" })).toBeOnTheScreen();
    expect(screen.getByText("Offline · last seen 42 min ago")).toBeOnTheScreen();
    expect(list.preferredId).toBeUndefined();
    await list.clearFromStrip("Home iMac");
  });

  it("Should offer a new session when the selected online computer has none", async () => {
    const list = await renderSaved([{ ...studio, sessions: [] }, home], onStudio);
    expect(screen.getByRole("button", { name: "New session" })).toBeOnTheScreen();
    expect(list.preferredId).toBe(studio.computer.computer.id);
    expect(screen.getByText("Start a session on this computer from your phone.")).toBeOnTheScreen();
    await list.clearFromStrip("Studio MacBook Pro");
  });

  it("Should name the selected computer when it stops allowing phone access", async () => {
    const denied = fixtureComputersByStatus.notAllowed;
    const filter = toggleFilter(NO_FILTER, "computer", denied.computer.id);
    const list = await renderSaved([studio], filter, [studio.computer, denied]);
    expect(screen.getByRole("header", { name: "Lab workstation" })).toBeOnTheScreen();
    expect(screen.getByText("Phone access not allowed")).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "See computers" })).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "New session" })).toBeNull();
    expect(list.preferredId).toBeUndefined();
    await list.switchLanguage();
    expect(screen.getByText("Acesso pelo celular não permitido")).toBeOnTheScreen();
    await list.switchLanguage("en");
    await list.clearFromStrip("Lab workstation");
  });

  it("Should let the user clear a blocked computer while another computer connects", async () => {
    const denied = fixtureComputersByStatus.notAllowed;
    const filter = toggleFilter(NO_FILTER, "computer", denied.computer.id);
    const list = await renderSaved("loading", filter, [
      fixtureComputersByStatus.connecting,
      denied,
    ]);
    expect(screen.queryByLabelText("Loading sessions")).toBeNull();
    expect(screen.getByText("Phone access not allowed")).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "See computers" })).toBeOnTheScreen();
    await list.clearFromStrip("Lab workstation");
  });

  it("Should keep the loading state when the selected computer is connecting", async () => {
    const connecting = fixtureComputersByStatus.connecting;
    const filter = toggleFilter(NO_FILTER, "computer", connecting.computer.id);
    await renderSaved("loading", filter, [connecting]);
    expect(screen.getByLabelText("Loading sessions")).toBeOnTheScreen();
  });

  it("Should still prefer the live computer for a new session after a failed account refresh", () => {
    const id = studio.computer.computer.id;
    const other = {
      ...studio,
      computer: { ...studio.computer, computer: { ...studio.computer.computer, id: "cmp_other" } },
    };
    const account = {
      status: "ready" as const,
      snapshots: [other.computer, studio.computer],
      stale: true,
    };
    const list = { status: "ready" as const, computers: [other, studio] };
    expect(selectedComputer(id, account, list).preferredId).toBe(id);
    const unavailable = { ...studio, live: false };
    expect(
      selectedComputer(id, account, { ...list, computers: [other, unavailable] }).preferredId
    ).toBeUndefined();
  });

  it("Should explain that no computer is online without cached sessions", async () => {
    const list = await renderSaved([emptyHome], project);
    expect(screen.getByRole("header", { name: "No computer is online." })).toBeOnTheScreen();
    await list.clearFromStrip("storefront");
  });

  it("Should name the other profiles when the default one has no session", async () => {
    const entry = { ...studio, sessions: [], profiles: ["default", "design"] };
    const list = await renderSaved([entry], NO_FILTER);
    expect(
      screen.getByRole("header", { name: "No sessions in the default profile" })
    ).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole("button", { name: "Show all profiles" }));
    expect(list.saved()).toEqual(toggleFilter(NO_FILTER, "profile", ALL_PROFILES));
  });

  it("Should explain a saved profile without sessions and keep it removable", async () => {
    const design = toggleFilter(NO_FILTER, "profile", "design");
    const list = await renderSaved([{ ...studio, sessions: [] }], design);
    expect(
      screen.getByRole("header", { name: "No sessions match these filters" })
    ).toBeOnTheScreen();
    expect(screen.getByRole("button", { name: "Remove filter design" })).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByRole("button", { name: "Clear filters" })[0]!);
    expect(list.saved()).toEqual(NO_FILTER);
  });

  it("Should say that no agent is always on, and lead back to every session", async () => {
    const onShelfChange = jest.fn();
    await renderSaved([studio], NO_FILTER, [studio.computer], { shelf: true, onShelfChange });
    expect(screen.getByRole("header", { name: "No always-on agents" })).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByRole("button", { name: "Show all sessions" })[0]!);
    expect(onShelfChange).toHaveBeenCalledWith(false);
  });

  it("Should name a computer whose release cannot list its agents", async () => {
    const { computer } = studio;
    const old = {
      ...studio,
      computer: { ...computer, computer: { ...computer.computer, version: "0.8.5" } },
    };
    await renderSaved([old], NO_FILTER, [old.computer], { shelf: true });
    expect(screen.getByText(/^Studio MacBook Pro runs an older CompozyOS\./)).toBeOnTheScreen();
  });

  it("Should ignore cached rows outside the selected computer", async () => {
    const list = await renderSaved([{ ...studio, live: false }, emptyHome], onHome);
    expect(screen.getByRole("button", { name: "See computers" })).toBeOnTheScreen();
    await list.clearFromStrip("Home iMac");
  });

  it("Should report no matches for a filter that hides cached rows", async () => {
    const list = await renderSaved([home], project);
    expect(
      screen.getByRole("header", { name: "No sessions match these filters" })
    ).toBeOnTheScreen();
    await list.switchLanguage();
    expect(screen.getByRole("button", { name: "Remover filtro storefront" })).toBeOnTheScreen();
    expect(
      screen.getByRole("header", { name: "Nenhuma sessão corresponde a estes filtros" })
    ).toBeOnTheScreen();
  });
});
