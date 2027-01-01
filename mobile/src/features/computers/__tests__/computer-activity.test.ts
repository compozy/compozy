import type { Locale } from "@compozy/i18n";

import { fixtureAlwaysOnSessions } from "@/data/fixture-always-on";
import { fixtureHomeSessions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { fixtureComputersByStatus } from "@/data/fixtures";
import type { SessionSummary } from "@/data/sessions";

import type { ComputerSessions } from "../../sessions/list/session-list-model";
import { activityLine, computerActivity } from "../computer-activity";

const { online, offline } = fixtureComputersByStatus;

const studio: ComputerSessions = {
  computer: online,
  sessions: fixtureStudioSessions,
  live: true,
  loaded: true,
  nextCursor: null,
};

function activityOf(entry: ComputerSessions) {
  return computerActivity([entry]).get(entry.computer.computer.id);
}

function lineOf(entry: ComputerSessions, locale: Locale = "en") {
  const activity = activityOf(entry);
  return activity && activityLine(activity, locale);
}

const withBadge = (badge: SessionSummary["badge"]) =>
  fixtureStudioSessions.filter(session => session.badge === badge);

describe("computer activity", () => {
  it("Should count the working and the needs-you sessions of a live computer", () => {
    expect(activityOf(studio)).toMatchObject({ working: 3, needsYou: 4 });
    expect(lineOf(studio)).toBe("3 working · 4 need you");
    expect(lineOf({ ...studio, sessions: withBadge("waiting-for-auth") })).toBe("1 needs you");
  });

  it("Should count the state of an always-on agent as its row shows it, in every profile", () => {
    const sessions = fixtureAlwaysOnSessions;
    expect(activityOf({ ...studio, sessions })).toMatchObject({ working: 1, needsYou: 1 });
    const otherProfiles = withBadge("waiting-for-input");
    const entry = { ...studio, sessions, otherProfiles };
    expect(activityOf(entry)).toMatchObject({ working: 1, needsYou: 2, total: sessions.length });
  });

  it("Should name each working agent of a project once", () => {
    const running = withBadge("running").slice(0, 2);
    const elsewhere = { ...running[0]!, workspace_id: "ws_docs" };
    const activity = activityOf({ ...studio, sessions: [...running, ...running, elsewhere] });
    expect(activity?.workingAgents).toEqual(
      [...running, elsewhere].map(session => ({
        workspaceId: session.workspace_id,
        agentName: session.agent_name,
      }))
    );
  });

  it("Should give only the number of sessions when nothing happens now", () => {
    expect(lineOf({ ...studio, sessions: withBadge("done") })).toBe("1 session");
    expect(lineOf({ ...studio, sessions: [] })).toBe("No sessions");
  });

  it("Should not show the last known rows as work in progress", () => {
    const home = { ...studio, computer: offline, sessions: fixtureHomeSessions, live: false };
    expect(activityOf(home)?.workingAgents).toEqual([]);
    expect(lineOf(home)).toBe(`${fixtureHomeSessions.length} sessions`);
  });

  it("Should mark a count as a minimum when the computer has more sessions", () => {
    const more = { ...studio, nextCursor: "page-2" };
    expect(lineOf({ ...more, sessions: withBadge("done") })).toBe("1+ sessions");
    // Every active session is on the phone, so only the quiet ones are missing.
    expect(lineOf(more)).toBe("3 working · 4 need you");
    const busy = { ...more, moreActive: true };
    expect(lineOf(busy)).toBe("3+ working · 4+ need you");
    expect(lineOf({ ...busy, sessions: withBadge("running") })).toBe("3+ working");
    expect(lineOf({ ...busy, sessions: withBadge("waiting-for-auth") })).toBe("1+ need you");
  });

  it("Should agree each count with its verb and noun in Portuguese", () => {
    expect(lineOf(studio, "pt-BR")).toBe("3 trabalhando · 4 precisam de você");
    const one = { ...studio, sessions: withBadge("waiting-for-auth") };
    expect(lineOf(one, "pt-BR")).toBe("1 precisa de você");
    expect(lineOf({ ...one, nextCursor: "page-2", moreActive: true }, "pt-BR")).toBe(
      "1+ precisam de você"
    );
    expect(lineOf({ ...studio, sessions: withBadge("done") }, "pt-BR")).toBe("1 sessão");
    expect(lineOf({ ...studio, sessions: [] }, "pt-BR")).toBe("Nenhuma sessão");
  });

  it("Should say nothing before the first answer of the computer", () => {
    expect(activityOf({ ...studio, sessions: [], loaded: false })).toBeUndefined();
  });
});
