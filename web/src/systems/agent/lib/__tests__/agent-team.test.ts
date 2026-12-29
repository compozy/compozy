// Suite: the Agents page's view model
// Invariant: one member per definition, each holding only its own places; an instance no definition
//   claims never becomes a member, so it is neither listed nor counted; a stopped agent keeps
//   explaining itself; attention outranks everything else.
// Boundary IN: `buildAgentTeam`, overall state, filters. Boundary OUT: the catalog's grouping,
//   owned by `internal/api/core`.
import { describe, expect, it } from "vitest";

import {
  TEAM_WORKSPACES,
  teamInstances,
  teamItemFixture,
  teamItems,
} from "../../mocks/team-fixtures";
import { agentInstanceFixture } from "../../mocks/instance-fixtures";
import {
  agentAddablePlaces,
  agentNowLine,
  agentOverallState,
  agentPulse,
  agentPulseEnd,
  agentAlwaysOn,
  agentUsageLine,
  agentsByAttention,
  buildAgentTeam,
  matchesAgentFilters,
  matchesAgentFocus,
} from "../agent-team";
import { agentPausePlain, agentPauseShort, agentPauseTitle } from "../agent-pause-copy";

const build = (items = teamItems(), instances = teamInstances()) =>
  buildAgentTeam({ items, instances, workspaces: TEAM_WORKSPACES });

describe("agentAddablePlaces", () => {
  const places = [{ id: "@user" }, { id: "ws-a" }, { id: "ws-b" }];

  it("Should offer every place for a user-level definition", () => {
    expect(agentAddablePlaces(places, ["@user", "ws-a"])).toEqual(places);
  });

  it("Should offer a repository-defined agent only where it resolves", () => {
    expect(agentAddablePlaces(places, ["ws-b"])).toEqual([{ id: "ws-b" }]);
  });
});

describe("agentPausePlain", () => {
  it("Should state the configured fatigue limit, not a fixed one", () => {
    const instance = agentInstanceFixture({ pause_reason: "fatigue", fatigue_limit: 3 });
    expect(agentPausePlain(instance)).toBe(
      "It stopped itself after 3 heartbeats in a row went wrong."
    );
    expect(agentPauseShort(instance)).toBe("Stopped after 3 failed heartbeats");
  });

  it("Should say it took the configured steps without you [UT-057]", () => {
    const instance = agentInstanceFixture({
      pause_reason: "unattended",
      unattended_turn_limit: 40,
    });
    expect(agentPausePlain(instance)).toBe("It took 40 steps without you.");
    expect(agentPauseShort(instance)).toBe("Took 40 steps without you");
  });

  it("Should name another agent as the cause, and no failed heartbeats", () => {
    const instance = agentInstanceFixture({ pause_reason: "agent" });
    expect(agentPauseTitle("agent")).toBe("Another agent paused it");
    expect(agentPauseShort(instance)).toBe("Another agent paused it");
    expect(agentPausePlain(instance)).toBe(
      "Its heartbeats wait until you or another agent resumes it."
    );
    expect(agentPauseTitle("agent", "pt-BR")).toBe("Outro agente pausou este agente");
  });
});

describe("buildAgentTeam", () => {
  it("Should give each agent one member with the places it works", () => {
    const team = build();
    const triage = team.find(member => member.name === "triage")!;
    expect(team.filter(member => member.name === "triage")).toHaveLength(1);
    expect(triage.places.map(place => place.label).sort()).toEqual(["advos", "compozy"]);
  });

  it("Should keep same-slug definitions apart and label them by origin", () => {
    const team = build(
      [
        teamItemFixture(
          { definition_digest: "a" },
          { definition_digest: "a", scopes: ["ws-compozy"] }
        ),
        teamItemFixture(
          { definition_digest: "b" },
          { definition_digest: "b", scopes: ["ws-advos"] }
        ),
      ],
      [agentInstanceFixture({ id: "one", workspace_id: "ws-advos", scope: "advos" })]
    );
    expect(team.map(member => member.origin)).toEqual(["compozy", "advos"]);
    expect(team.map(member => member.places.length)).toEqual([0, 1]);
  });

  it("Should not borrow or list an out-of-scope instance", () => {
    const team = build(
      [teamItemFixture({}, { scopes: ["ws-compozy"] })],
      [agentInstanceFixture({ workspace_id: "ws-advos", needs_attention: true })]
    );
    expect(team).toHaveLength(1);
    expect(team[0]!.places).toEqual([]);
    expect(team.filter(member => matchesAgentFocus(member, "needs-you"))).toEqual([]);
  });

  it("Should let a user-level definition claim its work in a project [#1340]", () => {
    const instance = agentInstanceFixture({ workspace_id: "ws-compozy", needs_attention: true });
    const team = build([teamItemFixture({}, { scopes: ["@user"] })], [instance]);
    expect(team).toHaveLength(1);
    expect(team[0]!.places.map(place => place.instance.id)).toEqual([instance.id]);
    expect(team.filter(member => matchesAgentFocus(member, "needs-you"))).toHaveLength(1);
  });

  it("Should leave a project's work to that project's own definition of the same name", () => {
    const team = build(
      [
        teamItemFixture(
          { definition_digest: "user" },
          { definition_digest: "user", scopes: ["@user"] }
        ),
        teamItemFixture(
          { definition_digest: "project" },
          { definition_digest: "project", scopes: ["ws-compozy"] }
        ),
      ],
      [agentInstanceFixture({ workspace_id: "ws-compozy" })]
    );
    expect(team.map(member => member.places.length)).toEqual([0, 1]);
  });

  it("Should neither list nor count an instance whose definition was deleted", () => {
    const team = build(teamItems(), [
      ...teamInstances(),
      agentInstanceFixture({
        id: "ainst-gone",
        agent_name: "orchestrator_full",
        label: "Orchestrator Full",
        state: "paused",
        pause_reason: "definition_missing",
      }),
    ]);
    expect(team.map(member => member.name)).not.toContain("orchestrator_full");
    expect(team.filter(member => matchesAgentFocus(member, "paused"))).toEqual(
      build().filter(member => matchesAgentFocus(member, "paused"))
    );
  });

  it("Should never read a paused instance with a failure report as working", () => {
    const team = build(
      [teamItemFixture()],
      [
        agentInstanceFixture({
          state: "paused",
          pause_reason: "fatigue",
          needs_attention: true,
          now: "",
        }),
      ]
    );
    expect(agentNowLine(team[0]!, null)).toEqual({
      text: "Stopped after 10 failed heartbeats",
      tone: "paused",
    });
  });

  it("Should keep the section of a definition that stopped being always-on", () => {
    const team = build(
      [teamItemFixture({ kind: "on_demand" })],
      [agentInstanceFixture({ state: "paused", pause_reason: "definition_not_always_on" })]
    );
    expect(agentAlwaysOn(team[0]!)).toBe(true);
  });

  it("Should name who owns an extension's agent", () => {
    const owner = build().find(member => member.name === "orchestrator")?.owner;
    expect(owner).toBe("An extension");
  });
});

describe("agent state across places", () => {
  it("Should let needs-you speak for an agent working elsewhere", () => {
    const member = build(
      [teamItemFixture({}, { scopes: ["ws-compozy", "ws-advos"] })],
      [
        agentInstanceFixture({ id: "one", activity: "working" }),
        agentInstanceFixture({ id: "two", needs_attention: true, workspace_id: "ws-advos" }),
      ]
    )[0]!;
    expect(agentOverallState(member)).toBe("needs-you");
  });

  it("Should derive an on-demand agent's state from its running sessions", () => {
    const general = build().find(member => member.name === "general")!;
    expect(agentOverallState(general)).toBe("working");
    expect(agentOverallState({ ...general, active: 0 })).toBe("idle");
  });

  it("Should sort whoever needs you first", () => {
    const sorted = build().filter(agentAlwaysOn).sort(agentsByAttention);
    expect(sorted[0]?.name).toBe("orchestrator");
  });
});

describe("agent filters", () => {
  const team = build();

  it("Should match the label, the description and where it works", () => {
    const shown = (query: string) =>
      team
        .filter(member => matchesAgentFilters(member, query, [], TEAM_WORKSPACES))
        .map(member => member.name);
    expect(shown("triage")).toEqual(["triage"]);
    expect(shown("breaks")).toEqual([]);
    expect(shown("what could break")).toEqual(["reviewer"]);
    expect(shown("advos")).toContain("general");
  });

  it("Should ignore accents in the search and in the label", () => {
    const member = { ...team[0]!, label: "Gestão de notas" };
    const matches = (query: string) => matchesAgentFilters(member, query, [], TEAM_WORKSPACES);
    expect(["gestao", "GESTÃO", "gestões"].map(matches)).toEqual([true, true, false]);
  });

  it("Should narrow by project, model and maker", () => {
    const chip = (field: string, value: string) => ({
      id: field,
      field,
      operator: "is" as const,
      values: [value],
    });
    const shown = (field: string, value: string) =>
      team
        .filter(member => matchesAgentFilters(member, "", [chip(field, value)], TEAM_WORKSPACES))
        .map(member => member.name);
    expect(shown("project", "ws-advos")).toEqual(["triage", "general"]);
    expect(shown("owner", "extension")).toEqual(["orchestrator"]);
    expect(shown("model", "codex")).toEqual([]);
  });

  it("Should focus on the agents in a state", () => {
    const needing = team.filter(member => matchesAgentFocus(member, "needs-you"));
    expect(needing.map(member => member.name)).toEqual(["orchestrator"]);
  });
});

describe("agentUsageLine", () => {
  const now = Date.parse("2026-11-01T12:00:00Z");

  it("Should lead with what's running", () => {
    expect(agentUsageLine({ active: 2, sessions: 128 }, now)).toBe("2 running now · 128 sessions");
  });

  it("Should say when it last ran", () => {
    const line = agentUsageLine(
      { active: 0, sessions: 1, lastActivityAt: "2026-11-01T10:00:00Z" },
      now
    );
    expect(line).toBe("Last used 2h ago · 1 session");
  });

  it("Should only claim never used when metrics said so", () => {
    expect(agentUsageLine({ active: 0, sessions: 0 }, now)).toBe("Never used");
    expect(agentUsageLine({ active: 0 }, now)).toBe("Starts when you ask");
  });
});

describe("agentPulse", () => {
  it("Should say nothing when activity is unknown, rather than claim none", () => {
    expect(agentPulse(null, new Date(2026, 11, 14))).toBeNull();
  });

  it("Should sum the last two weeks", () => {
    const pulse = agentPulse(
      {
        reports_by_day: [{ day: "2026-10-30", quiet: 4, told: 3, needed_you: 1 }],
        cost_by_project: [],
        busy_by_hour: [],
      },
      new Date(2026, 9, 30)
    );
    expect(pulse).toEqual({
      values: [8],
      reports: 4,
      dailyReports: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4],
    });
  });

  it.each([13, 15])(
    "Should keep both ends of the daemon's Dec 1–14 window when the browser is on Dec %i",
    browserDay => {
      const first = [{ day: "2026-12-01", quiet: 0, told: 2, needed_you: 0 }];
      const last = [{ day: "2026-12-14", quiet: 1, told: 0, needed_you: 3 }];
      const end = agentPulseEnd([last, first], new Date(2026, 11, browserDay));
      const early = agentPulse({ reports_by_day: first }, end);
      const fresh = agentPulse({ reports_by_day: last }, end);
      expect(early?.dailyReports[0]).toBe(2);
      expect(early?.reports).toBe(2);
      expect(fresh?.dailyReports.at(-1)).toBe(3);
      expect(fresh?.reports).toBe(3);
    }
  );

  it("Should keep calendar gaps and omit quiet checks from the card's daily reports", () => {
    const pulse = agentPulse(
      {
        reports_by_day: [
          { day: "2026-10-30", quiet: 1, told: 2, needed_you: 0 },
          { day: "2026-11-01", quiet: 5, told: 0, needed_you: 0 },
          { day: "2026-11-02", quiet: 0, told: 1, needed_you: 2 },
        ],
      },
      new Date(2026, 10, 12)
    );
    expect(pulse?.dailyReports).toEqual([2, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0]);
    expect(pulse?.reports).toBe(5);
  });
});
