// Invariant: each editor's form reads and writes its file without losing anything, and a file the
// form can't hold is refused rather than rewritten.
// Owner: the pure file libs; canonical suite for UT-076 and the parsing half of UT-078.
import { describe, expect, it } from "vitest";

import type { AgentInstanceCheckIn } from "../../types";

import { checkInActivity, checkInReason } from "../agent-check-in-activity";
import {
  actionIdFor,
  countAuthorityChanges,
  isCheckInWritableTool,
} from "../agent-check-in-authority";
import { summarizeToolCalls, toolCallLine } from "../agent-check-in-tool-calls";
import { agentAuthorityCopy } from "../agent-instance";
import {
  LOOK_AT_IDS,
  blankCheckIns,
  composeCheckInsFile,
  floorStop,
  parseCheckInsFile,
  previewNextCheckIn,
  scheduleSummary,
  type CheckInSettings,
} from "../agent-check-in-form";
import {
  fileBlockCopy,
  fileProblem,
  parseFrontmatter,
  splitFrontmatter,
} from "../agent-frontmatter";
import {
  composeMemoryFile,
  countMemoryChanges,
  formatMemoryDate,
  isMemoryRule,
  memoryFullness,
  memoryNoteExpired,
  memoryNoteMatches,
  memoryPercent,
  parseMemoryFile,
  withMemoryKind,
  type MemoryFilter,
  type MemoryNote,
} from "../agent-memory-notes";
import { BLANK_SOUL, composeSoulFile, parseSoulFile } from "../agent-soul-form";

const DEFAULTS = { defaultStop: 2, timezone: "America/Sao_Paulo" };

const CHECK_INS_FILE = `---
version: 1
enabled: true
summary: "Keeps issues moving"
preferences:
  min_interval: 1h
  active_hours:
    - timezone: America/Sao_Paulo
      start: "09:00"
      end: "19:00"
  quiet_windows:
    - timezone: America/Sao_Paulo
      start: "12:00"
      end: "13:00"
context:
  include: [session_health, monitors_fired]
---
Flag stalled sessions and PRs waiting on me.
`;

function settingsOf(source: string): CheckInSettings {
  const parsed = parseCheckInsFile(source, DEFAULTS);
  expect(parsed.block).toBeNull();
  return parsed.settings;
}

describe("HEARTBEAT.md form", () => {
  it("Should read the file's keys into the form", () => {
    expect(settingsOf(CHECK_INS_FILE)).toMatchObject({
      stop: 3,
      hours: [9, 19],
      lunch: true,
      looksAt: ["session_health", "monitors_fired"],
      also: "Flag stalled sessions and PRs waiting on me.",
      timezone: "America/Sao_Paulo",
      kept: { version: 1, enabled: true, summary: "Keeps issues moving" },
    });
  });

  it("Should round-trip every form field through the file", () => {
    const settings = settingsOf(CHECK_INS_FILE);
    const edited: CheckInSettings = {
      ...settings,
      stop: 1,
      hours: [8, 24],
      lunch: false,
      looksAt: ["automations_failed"],
      also: "Watch the **nightly** build.",
    };
    const reread = settingsOf(composeCheckInsFile(edited));
    expect({ ...reread, kept: null }).toEqual({
      ...edited,
      kept: null,
    });
    expect(reread.kept.summary).toBe("Keeps issues moving");
  });

  it("Should keep the file's own interval spelling until the slider moves", () => {
    const composed = composeCheckInsFile(settingsOf(CHECK_INS_FILE));
    expect(composed).toContain('min_interval: "1h"');
    expect(composeCheckInsFile({ ...settingsOf(CHECK_INS_FILE), stop: 4 })).toContain(
      'min_interval: "120m"'
    );
  });

  it("Should not invent keys a file left out", () => {
    const source = "---\nversion: 1\nenabled: true\n---\nJust watch things.\n";
    const composed = composeCheckInsFile(settingsOf(source));
    expect(composed).toBe(source);
  });

  // UT-043: check-in authority keys stay in the form instead of forcing the raw view.
  const AUTHORITY_FILE = `---
version: 1
enabled: true
check_ins:
  allow_writes:
    - "mcp__github__*"
  max_tool_calls: 5
actions:
  - id: "triage"
    title: "Triage new issues"
    instructions: "Label each new issue.\\nSay which need me."
    auto_accept: true
---
Watch issues.
`;

  it("Should compare canonical authority and use daemon writable metadata", () => {
    const first = {
      writes: ["b", "a", "a"],
      actions: [
        { id: "b", title: "B", instructions: "B", autoAccept: false },
        { id: "a", title: "A", instructions: "A", autoAccept: true },
      ],
      caps: { max_tool_calls: 5, max_write_calls: 2 },
    };
    const second = {
      writes: ["a", "b"],
      actions: [...first.actions].reverse(),
      caps: { max_write_calls: 2, max_tool_calls: 5 },
    };
    expect(countAuthorityChanges(first, second)).toBe(0);
    expect(countAuthorityChanges(first, { ...second, writes: ["a"] })).toBe(1);
    expect(isCheckInWritableTool({ check_in_writable: true })).toBe(true);
    expect(isCheckInWritableTool({ check_in_writable: false })).toBe(false);
  });

  it("Should round-trip check_ins and actions through the form, caps untouched [UT-043]", () => {
    const settings = settingsOf(AUTHORITY_FILE);
    expect(settings.authority).toEqual({
      writes: ["mcp__github__*"],
      caps: { max_tool_calls: 5 },
      actions: [
        {
          id: "triage",
          title: "Triage new issues",
          instructions: "Label each new issue.\nSay which need me.",
          autoAccept: true,
        },
      ],
    });
    const edited: CheckInSettings = {
      ...settings,
      authority: {
        ...settings.authority,
        writes: ["mcp__github__*", "compozy__notify"],
        actions: [
          ...settings.authority.actions,
          { id: "close-stale", title: "Close stale", instructions: "Close it.", autoAccept: false },
        ],
      },
    };
    const composed = composeCheckInsFile(edited);
    expect(composed).toContain("  max_tool_calls: 5");
    expect(settingsOf(composed).authority).toEqual(edited.authority);
    expect(composeCheckInsFile(settings)).toBe(AUTHORITY_FILE);
  });

  it.each([
    ["an unknown check_ins key", "---\ncheck_ins:\n  allow_reads: [x]\n---\n"],
    ["allow_writes that isn't a list", "---\ncheck_ins:\n  allow_writes: compozy__notify\n---\n"],
    [
      "an action with an unknown key",
      '---\nactions:\n  - id: "a"\n    title: "A"\n    instructions: "B"\n    when: "now"\n---\n',
    ],
  ])("Should send %s to the raw file [UT-043]", (_name, source) => {
    expect(parseCheckInsFile(source, DEFAULTS).block).toBe("settings");
  });

  it("Should say when check-in changes wait for approval, and nothing otherwise [UT-043]", () => {
    expect(agentAuthorityCopy({ authority_status: "unapproved" })).toBe(
      "Check-in changes need your approval"
    );
    expect(agentAuthorityCopy({ authority_status: "approved" })).toBe("");
    expect(agentAuthorityCopy({ authority_status: "none" })).toBe("");
  });

  it("Should give a new action an id the file accepts, never a taken one", () => {
    expect(actionIdFor("Triage new issues!", [])).toBe("triage-new-issues");
    expect(actionIdFor("42 things", ["things"])).toBe("things-2");
    expect(actionIdFor("Publicar correção", [])).toBe("publicar-correcao");
    expect(actionIdFor("", [])).toBe("action");
  });

  it.each([
    ["two active windows", `---\npreferences:\n  active_hours:\n    - {timezone: UTC}\n---\n`],
    [
      "an overnight window",
      `---\npreferences:\n  active_hours:\n    - timezone: UTC\n      start: "22:00"\n      end: "06:00"\n---\n`,
    ],
    ["an interval between stops", `---\npreferences:\n  min_interval: 45m\n---\n`],
    [
      "a custom quiet window",
      `---\npreferences:\n  quiet_windows:\n    - timezone: UTC\n      start: "15:00"\n      end: "16:00"\n---\n`,
    ],
    ["an unknown context source", `---\ncontext:\n  include: [weather]\n---\n`],
    ["a retired task context source", `---\ncontext:\n  include: [task]\n---\n`],
    ["a comment", `---\n# keep this\nenabled: true\n---\n`],
  ])("Should refuse %s", (_name, source) => {
    expect(parseCheckInsFile(source, DEFAULTS).block).toBe("settings");
  });

  it("Should show every source and all day when the file says nothing about them", () => {
    expect(settingsOf("---\nversion: 1\nenabled: true\n---\n")).toMatchObject({
      hours: [0, 24],
      lunch: false,
      looksAt: LOOK_AT_IDS,
    });
  });

  it("Should describe no file the way the daemon runs it", () => {
    const form = blankCheckIns({ defaultStop: 2, timezone: "UTC" });
    expect(form).toMatchObject({ hours: [0, 24], lunch: false, looksAt: LOOK_AT_IDS });
    expect(scheduleSummary(form, true)).toBe("Every 30 min, all day");
  });

  it("Should show the work log source a HEARTBEAT.md includes and keep it through a save", () => {
    const source = "---\ncontext:\n  include: [session_health, work_log]\n---\n";
    const settings = settingsOf(source);
    expect(settings.looksAt).toEqual(["session_health", "work_log"]);
    expect(LOOK_AT_IDS).toContain("work_log");
    expect(settingsOf(composeCheckInsFile(settings)).looksAt).toEqual([
      "session_health",
      "work_log",
    ]);
  });

  it("Should keep every source off through a save instead of falling back to every source", () => {
    const form = settingsOf(CHECK_INS_FILE);
    const body = composeCheckInsFile({ ...form, looksAt: [] });
    expect(body).toContain("include: []");
    expect(settingsOf(body).looksAt).toEqual([]);
  });

  it("Should refuse guidance the Markdown field would flatten", () => {
    expect(parseCheckInsFile("---\nversion: 1\n---\n# Heading\n", DEFAULTS).block).toBe("heading");
  });
});

describe("the floor and the next heartbeat", () => {
  it("Should stop at the configured floor, or the first stop without one", () => {
    expect(floorStop("15m")).toBe(1);
    expect(floorStop("20m")).toBe(2);
    expect(floorStop(undefined)).toBe(0);
  });

  it("Should preview from the real clock and skip lunch", () => {
    const settings = settingsOf(CHECK_INS_FILE);
    expect(previewNextCheckIn(settings, 11.5)).toEqual({
      day: "Today",
      time: "13:00",
      distance: "in 1 hr 30 min",
    });
    expect(previewNextCheckIn(settings, 18.5)).toEqual({ day: "Tomorrow", time: "09:00" });
  });
});

describe("SOUL.md form", () => {
  const file = `---
version: "1"
role: "Issue triager"
tone:
  - "friendly"
principles:
  - "Stay quiet"
constraints:
  - "Merge anything on its own"
tags:
  - "ops"
---
Keep this project's issues moving.

- Hand reviews to **Reviewer**
`;

  it("Should keep keys the page doesn't edit through a save", () => {
    const { form, block } = parseSoulFile(file);
    expect(block).toBeNull();
    expect(form).toMatchObject({ tone: "friendly", never: ["Merge anything on its own"] });
    expect(composeSoulFile(form)).toBe(file);
  });

  it("Should map an unlisted tone to Your own and back", () => {
    const { form } = parseSoulFile(`---\ntone: "Calm and dry"\n---\nBody\n`);
    expect(form).toMatchObject({ tone: "custom", customTone: "Calm and dry" });
    expect(composeSoulFile(form)).toContain('- "Calm and dry"');
  });

  it("Should leave tone out of a file that never set one", () => {
    const { form } = parseSoulFile("Only a body\n");
    expect(form.tone).toBeNull();
    expect(composeSoulFile(form)).not.toContain("tone");
  });

  it("Should give a new file a version and the page's default tone", () => {
    expect(composeSoulFile({ ...BLANK_SOUL, body: "Do it" })).toBe(
      '---\nversion: "1"\ntone:\n  - "direct"\n---\nDo it\n'
    );
  });

  it.each([
    ["table", "---\nversion: 1\n---\n| Step | Who |\n| --- | --- |\n| Tag | Ana |\n"],
    ["heading", "# Soul\n\nDefine persona.\n"],
    ["quote", "> Be kind\n"],
    ["code", "```\nmake\n```\n"],
    ["settings", "---\nfavorite_color: blue\n---\nBody\n"],
    ["settings", "---\ntone:\n  - direct\n  - friendly\n---\nBody\n"],
    ["mistake", "---\ntone: direct\n"],
  ])("Should open a file with %s in Advanced only", (block, source) => {
    expect(parseSoulFile(source).block).toBe(block);
  });

  it("Should say why, in plain words", () => {
    expect(fileBlockCopy("table")).toBe(
      "This file has a table the editor can't show, so it opens here. Nothing gets lost."
    );
  });

  it("Should turn a server diagnostic into page copy", () => {
    expect(
      fileProblem([
        { message: "ignored", severity: "warning" },
        { message: "SOUL.md frontmatter is not valid YAML", line: 2, severity: "error" },
      ])
    ).toBe("Line 2: This file is not valid YAML");
  });
});

describe("frontmatter subset", () => {
  it("Should read nested maps, lists of maps and flow lists", () => {
    const parts = splitFrontmatter(CHECK_INS_FILE);
    expect(parseFrontmatter(parts?.metadata ?? "")).toMatchObject({
      preferences: {
        min_interval: "1h",
        active_hours: [{ timezone: "America/Sao_Paulo", start: "09:00", end: "19:00" }],
      },
      context: { include: ["session_health", "monitors_fired"] },
    });
  });

  it("Should still read plain numbers and text that YAML reads the same way", () => {
    expect(
      parseFrontmatter('version: 1\nratio: 1.5\nat: 09:00\nname: v1.2.3\nwith: {"max": 3}')
    ).toEqual({ version: 1, ratio: 1.5, at: "09:00", name: "v1.2.3", with: { max: 3 } });
  });

  it("Should read keys named like built-in object properties as plain settings", () => {
    const parsed = parseFrontmatter("with:\n  constructor: a\n  toString: b\n  __proto__: c");
    const values = parsed?.with as Record<string, unknown>;
    expect(Object.entries(values)).toEqual([
      ["constructor", "a"],
      ["toString", "b"],
      ["__proto__", "c"],
    ]);
    expect(parseFrontmatter("with:\n  constructor: a\n  constructor: b")).toBeNull();
  });

  it("Should read a file without frontmatter as all body", () => {
    expect(splitFrontmatter("Hello")).toEqual({ metadata: null, body: "Hello" });
  });

  it.each([
    "key: |\n  block",
    "key: &anchor value",
    "a: 1\na: 2",
    "\tkey: value",
    // YAML reads these as a boolean, a null or a number; taken as text, a save would quote them.
    "key: True",
    "key: NULL",
    "key: 0x1F",
    "key: 1e3",
    "key: .5",
    "key: +1",
    "key: 010",
    "key: 12345678901234567890",
    'with: {"id": 12345678901234567890}',
  ])("Should give up on %j", metadata => {
    expect(parseFrontmatter(metadata)).toBeNull();
  });
});

describe("MEMORY.md notes", () => {
  const file = `- 2026-10-31 · compozy · Dispatch one executor per issue.
- 2026-11-02 · reloaddev · Preview deploys · need \`make preview\`. · until 2026-12-01
Prefer short status updates.

- 2026-11-01 · you · Ana is out. · until 2026-11-10
`;

  it("Should tell learned lines from the person's own", () => {
    const { notes } = parseMemoryFile(file);
    expect(notes).toHaveLength(4);
    expect(notes[0]).toMatchObject({ learnedIn: "compozy", date: "2026-10-31" });
    expect(notes[1]).toMatchObject({
      learnedIn: "reloaddev",
      text: "Preview deploys · need `make preview`.",
      until: "2026-12-01",
    });
    expect(notes[2]).toMatchObject({ text: "Prefer short status updates." });
    expect(notes[2]?.learnedIn).toBeUndefined();
    expect(notes[3]).toMatchObject({ until: "2026-11-10" });
    expect(notes[3]?.learnedIn).toBeUndefined();
  });

  it("Should write an untouched file back byte for byte", () => {
    expect(composeMemoryFile(parseMemoryFile(file))).toBe(file);
  });

  it("Should change only the edited line", () => {
    const parsed = parseMemoryFile(file);
    const notes = parsed.notes.map((note, index) =>
      index === 0 ? { ...note, text: "One worker per issue.", line: undefined } : note
    );
    expect(composeMemoryFile({ ...parsed, notes })).toBe(
      file.replace("Dispatch one executor per issue.", "One worker per issue.")
    );
  });

  it("Should read a rule line as a rule and write it back byte for byte", () => {
    const withRules = `- [rule] File issues through report-writer\n${file}- [rule]   \n- [rule]\n`;
    const parsed = parseMemoryFile(withRules);
    expect(parsed.notes[0]).toEqual({
      id: "line-0",
      kind: "rule",
      text: "File issues through report-writer",
      gap: 0,
      line: "- [rule] File issues through report-writer",
    });
    // A rule needs words; a bare marker stays the note it always was.
    expect(parsed.notes.filter(isMemoryRule)).toHaveLength(1);
    const withoutId = ({ id: _id, ...note }: MemoryNote) => note;
    expect(parsed.notes.slice(1, 5).map(withoutId)).toEqual(
      parseMemoryFile(file).notes.map(withoutId)
    );
    expect(composeMemoryFile(parsed)).toBe(withRules);
  });

  it("Should rewrite only the line whose kind changed, dropping what a rule can't carry", () => {
    const parsed = parseMemoryFile(file);
    const asRule = parsed.notes.map((note, index) =>
      index === 3 ? withMemoryKind(note, "rule") : note
    );
    const ruled = composeMemoryFile({ ...parsed, notes: asRule });
    expect(ruled).toBe(
      file.replace("- 2026-11-01 · you · Ana is out. · until 2026-11-10", "- [rule] Ana is out.")
    );
    expect(memoryNoteExpired(asRule[3]!, "2027-01-01")).toBe(false);
    const back = asRule.map(note => withMemoryKind(note, "note"));
    expect(composeMemoryFile({ ...parsed, notes: back })).toBe(
      file.replace("- 2026-11-01 · you · Ana is out. · until 2026-11-10", "Ana is out.")
    );
    expect(countMemoryChanges(asRule, parsed.notes)).toBe(1);
    // Back to a note it has lost its date and end, so the file still differs from the saved one.
    expect(countMemoryChanges(back, parsed.notes)).toBe(1);
    const broken = {
      id: "new",
      kind: "rule" as const,
      text: "Ask before deploying.\n  Never publish secrets. ",
      gap: 0,
    };
    const carriage = { ...broken, text: "Ask first.\rThen deploy.\r\nReport back." };
    expect(composeMemoryFile({ notes: [carriage], tail: "\n" })).toBe(
      "- [rule] Ask first. Then deploy. Report back.\n"
    );
    expect(composeMemoryFile({ notes: [broken], tail: "\n" })).toBe(
      "- [rule] Ask before deploying. Never publish secrets.\n"
    );
  });

  it("Should count a rule as the person's, and show it alone under Rules", () => {
    const { notes } = parseMemoryFile(`- [rule] Ask first\n${file}`);
    const shown = (filter: MemoryFilter) =>
      notes.filter(note => memoryNoteMatches(note, filter, "")).map(note => note.text);
    expect(shown("rules")).toEqual(["Ask first"]);
    expect(shown("yours")).toEqual(["Ask first", "Prefer short status updates.", "Ana is out."]);
    expect(shown("learned")).not.toContain("Ask first");
  });

  it("Should treat a bad date as the person's own line", () => {
    const { notes } = parseMemoryFile("- 2026-13-45 · compozy · Not a date\n");
    expect(notes[0]?.learnedIn).toBeUndefined();
  });

  it("Should expire a note only after its until day", () => {
    expect(memoryNoteExpired({ until: "2026-11-01" }, "2026-11-01")).toBe(false);
    expect(memoryNoteExpired({ until: "2026-10-31" }, "2026-11-01")).toBe(true);
  });

  it("Should show dates plainly", () => {
    expect(formatMemoryDate("2026-11-02", "2026-11-01")).toBe("Nov 2");
    expect(formatMemoryDate("2025-11-02", "2026-11-01")).toBe("Nov 2, 2025");
  });

  it("Should read fullness from the larger of lines and bytes", () => {
    const budget = { lines: 20, max_lines: 200, bytes: 23_000, max_bytes: 24_576 };
    expect(memoryPercent(budget)).toBe(94);
    expect(memoryFullness(94, 3)).toBe("almost");
    expect(memoryFullness(89, 3)).toBe("fine");
    expect(memoryFullness(100, 3)).toBe("almost");
    expect(memoryFullness(100, 0)).toBe("full");
  });
});

describe("check-in activity", () => {
  const now = new Date(2026, 10, 1, 14, 12);
  const at = (hour: number, minute = 0) => new Date(2026, 10, 1, hour, minute).toISOString();
  type Row = Omit<
    AgentInstanceCheckIn,
    | "occurrence_id"
    | "tool_calls"
    | "tools_status"
    | "proposals"
    | "read_evidence"
    | "unsatisfied_reads"
    | "sources"
    | "quiet_reason"
    | "evidence"
    | "called_model"
  > &
    Partial<AgentInstanceCheckIn>;
  const rows = (items: readonly Row[]): AgentInstanceCheckIn[] =>
    items.map(item => ({
      occurrence_id: `occ-${item.id}`,
      proposals: { auto_accepted: 0, waiting: 0 },
      tool_calls: [],
      tools_status: "enabled",
      read_evidence: [],
      unsatisfied_reads: [],
      sources: [],
      quiet_reason: "",
      evidence: "recorded",
      called_model: false,
      ...item,
    }));

  it("Should carry the cases of its picked proposals on a heartbeat", () => {
    const picked = {
      id: "case-1",
      attempt_id: "attempt-1",
      proposal_index: 0,
      proposal_title: "Look",
    };
    const told = { result: "reported", reason: "reported" } as const;
    const { recent } = checkInActivity(
      rows([
        { ...told, id: "c1", created_at: at(9) },
        {
          ...told,
          id: "c2",
          created_at: at(10),
          proposals: { auto_accepted: 0, waiting: 0, cases: [picked] },
        },
      ]),
      now
    );
    expect(recent.map(item => item.cases)).toEqual([[picked], undefined]);
  });

  it.each([true, false])(
    "Should not call a heartbeat with a failed source all quiet (model called: %s)",
    calledModel => {
      const { past, recent } = checkInActivity(
        rows([
          {
            id: "c1",
            result: "quiet",
            reason: "quiet",
            created_at: at(9),
            called_model: calledModel,
            sources: [
              {
                source_id: "alerts",
                polled: true,
                result: "failed",
                items: 0,
                items_missing: 0,
                error: { code: "source_timeout", detail: "The alarm API timed out" },
              },
            ],
          },
        ]),
        now,
        "en",
        at(1)
      );
      expect(recent.map(item => item.title)).toEqual(["A source couldn't be checked"]);
      expect(past.map(item => item.cell)).toEqual(["failed"]);
    }
  );

  it("Should not call a skipped heartbeat quiet", () => {
    const { recent } = checkInActivity(
      rows([{ id: "c1", result: "skipped", reason: "heartbeat_invalid", created_at: at(9) }]),
      now
    );
    expect(recent.map(item => item.title)).toEqual(["Skipped"]);
  });

  it("Should leave quiet heartbeats to the grouped read and keep what mattered", () => {
    const { recent, past } = checkInActivity(
      rows([
        { id: "c1", result: "quiet", reason: "digest_empty", created_at: at(9) },
        { id: "c2", result: "quiet", reason: "digest_unchanged", created_at: at(9, 30) },
        {
          id: "c3",
          result: "reported",
          reason: "reported",
          detail: "Tokens are stuck.",
          created_at: at(10),
        },
        { id: "c4", result: "failed", reason: "triage_timeout", created_at: at(10, 30) },
        {
          id: "c5",
          result: "quiet",
          reason: "digest_empty",
          created_at: new Date(2026, 9, 31, 9).toISOString(),
        },
        { id: "c6", result: "skipped", reason: "quiet_window", created_at: at(7) },
      ]),
      now,
      "en",
      at(8)
    );
    expect(past.map(item => item.cell)).toEqual(["quiet", "quiet", "quiet", "told", "failed"]);
    expect(recent.map(item => item.title)).toEqual([
      "Couldn't finish",
      "Told you something",
      // Older than the recorded history, so no group counts it.
      "Skipped",
    ]);
    expect(recent[0]?.description).toBe("It ran out of time.");
    expect(recent[1]?.description).toBe("Tokens are stuck.");
  });

  it("Should lead a configuration diagnostic with its advice and keep the provider detail", () => {
    const { recent } = checkInActivity(
      rows([
        {
          id: "c1",
          result: "failed",
          reason: "triage_config_unavailable",
          detail: 'acp: model "haiku" is unavailable',
          created_at: at(9),
        },
      ]),
      now
    );
    expect(recent[0]?.description).toBe(
      "Its heartbeat model or runtime options were rejected. Check its model settings. " +
        'acp: model "haiku" is unavailable'
    );
  });

  // Invariant (U5): a check-in that used tools, or ran without them, keeps its own history row.
  it("Should keep a check-in with tool calls or tools off out of a quiet run", () => {
    const call = {
      seq: 1,
      tool_id: "mcp__github__create_issue_comment",
      backend: "mcp",
      mcp_server: "github",
      access: "write",
      decision: "allowed",
      outcome: "ok",
      effect: "done",
      duration_ms: 420,
      matched_read_ids: [],
    };
    const { recent } = checkInActivity(
      rows([
        { id: "c1", result: "quiet", reason: "digest_empty", created_at: at(9) },
        {
          id: "c2",
          result: "quiet",
          reason: "digest_empty",
          created_at: at(9, 30),
          tool_calls: [call],
        },
        {
          id: "c3",
          result: "quiet",
          reason: "digest_empty",
          created_at: at(10),
          tools_status: "unavailable",
        },
        { id: "c4", result: "quiet", reason: "digest_empty", created_at: at(10, 30) },
      ]),
      now
    );
    expect(recent.map(item => item.key)).toEqual(["c4", "c3", "c2", "c1"]);
    expect(recent[1]?.tools).toBe("Tools unavailable");
    expect(recent[2]?.toolCalls).toEqual([call]);
    // Its approved write published an activity report, so it told you something.
    expect(recent[2]).toMatchObject({ title: "Told you something", told: true });
    expect(recent[0]?.tools ?? recent[0]?.toolCalls).toBeUndefined();
    const read = { ...call, tool_id: "mcp__github__list_issues", access: "read" };
    expect(toolCallLine(summarizeToolCalls([read]))).toBe("Check-in used 1 tool");
    expect(toolCallLine(summarizeToolCalls([read, call]))).toBe("Check-in used 2 tools · 1 change");
  });

  it("Should turn every reason into a sentence, and an unknown one into a safe default", () => {
    expect(checkInReason("session_prompt_active")).toBe(
      "It was busy in its main chat, so it skipped this one."
    );
    expect(checkInReason("brand_new_code")).toBe("It skipped this one.");
  });
});
