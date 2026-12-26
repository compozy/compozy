// Invariant: the empty list explains the selected computer's state and keeps the filter removable.
import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen } from "@testing-library/react-native";

import { fixtureHomeSessions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus } from "@/data/fixtures";
import { createMemoryStore } from "@/data/key-value-store";
import type { ComputerSnapshot } from "@/data/types";

import { NO_FILTER, toggleFilter, type SessionListFilter } from "../session-list-filter";
import { selectedComputer, type ComputerSessions } from "../session-list-model";
import { SessionViewStore } from "../session-view-store";
import { SessionsList } from "../sessions-list";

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
  computers: ComputerSessions[],
  filter: SessionListFilter,
  snapshots: ComputerSnapshot[] = computers.map(entry => entry.computer)
) {
  const storage = createMemoryStore();
  new SessionViewStore(storage).setFilter(filter);
  const list = new SessionViewStore(storage);
  const state = { status: "ready" as const, computers };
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
  };
  await render(
    <LocaleProvider locale="en">
      <SessionsList {...props} />
    </LocaleProvider>
  );
  return {
    preferredId,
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

  it("Should explain that no computer is online without cached sessions", async () => {
    const list = await renderSaved([emptyHome], project);
    expect(screen.getByRole("header", { name: "No computer is online." })).toBeOnTheScreen();
    await list.clearFromStrip("storefront");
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
