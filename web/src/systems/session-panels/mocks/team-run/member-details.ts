/** The part and the session of each member, for the member view. */
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import type { TeamMemberDetail } from "../../lib/team-run/part-types";
import type { TeamMember, TeamRun } from "../../lib/team-run/types";
import type { PanelAction } from "../../types";
import { teamAction } from "./build-run";
import { TEAM_NOW } from "./members";
import { teamMessages } from "./messages";

const BRIEFS: Readonly<Record<string, string>> = {
  "s1-stream":
    "Show the page as sharp as a normal browser.\n\n- Text stays sharp on a **Retina** screen.\n- A resize shows no blur after half a second.\n- Tell `s5-window` when the size message is final.",
  "s2-native":
    "Put a native page inside the desktop window.\n\n- It must not cover menus or dialogs.\n- It must move with the window.",
  "s3-contracts": "Write one list of messages that the app and the browser both use.",
  "s4-media-journal": "Keep a history of every image and download, with the page it came from.",
  "s5-window": "Let a person move and resize the browser window without losing the page.",
  "s6-home": "Draw a start page, and open the same tabs after a restart.",
  "review-fable": "Check the plan first. Then check the live view. Return clear points, not style.",
};

const RESULTS: Readonly<Record<string, string>> = {
  "s3-contracts": `Both sides now use **one list of 14 messages**. The final version is \`a90be11\`.

## What changed

- Each message has one owner, so two members never write the same one.
- \`resize\` carries the final size **and** the screen density.
- A message that a side does not know is ignored, not an error.

## What I ran

| Check | Result |
|---|---|
| Contract tests | 61 passed |
| Generated files | No difference |`,
};

/** The branch of each member with its own working copy, and its pull request. */
const BRANCHES: Readonly<Record<string, { branch: string; pullRequest?: number }>> = {
  "s1-stream": { branch: "browser/live-view", pullRequest: 1482 },
  "s2-native": { branch: "browser/native-page" },
  "s3-contracts": { branch: "browser/messages", pullRequest: 1479 },
  "s4-media-journal": { branch: "browser/history" },
  "s5-window": { branch: "browser/window" },
  "s6-home": { branch: "browser/start-page" },
};

/** The turn ends, and the member stays. */
export function stopTurn(name: string): PanelAction {
  return teamAction(`stop-${name}`, "Stop the turn", {
    confirm: {
      title: `Stop ${name}'s turn?`,
      body: `${name} stops what it is doing and stands by. It stays in the swarm.`,
      action_label: "Stop the turn",
    },
  });
}

export function removeMember(name: string): PanelAction {
  return teamAction(`retire-${name}`, "Remove from the swarm", {
    tone: "destructive",
    confirm: {
      title: `Remove ${name} from the swarm?`,
      body: "It stops now and leaves the swarm. Its messages stay, and its work stays in its own folder.",
      action_label: "Remove from the swarm",
    },
  });
}

/** What the program sends for a member: stop a turn that runs, and remove a member that is here. */
export function memberActions(member: TeamMember): readonly PanelAction[] {
  const { name, state, role } = member;
  if (role === "lead" || state === "finished" || state === "closed") return [];
  return state === "working" ? [stopTurn(name), removeMember(name)] : [removeMember(name)];
}

/** The answer of the member part. */
export function memberDetail(run: TeamRun, listed: TeamMember): TeamMemberDetail {
  const { name } = listed;
  const messages = teamMessages(run).filter(message => message.from === name);
  const result = listed.state === "finished" ? (RESULTS[name] ?? listed.headline) : undefined;
  const images = new Map(messages.flatMap(message => message.images).map(item => [item.id, item]));
  const brief = BRIEFS[name] ?? (listed.role === "lead" ? undefined : listed.task);
  return {
    member: { ...listed, actions: memberActions(listed) },
    needs: run.attention.filter(item => item.member === name),
    brief: brief ? { text: brief, truncated: false } : undefined,
    result: result ? { text: result, truncated: false } : undefined,
    messages,
    images: [...images.values()],
  };
}

/** The session of a member. */
export function memberSession(member: TeamMember): SessionPayload {
  const { branch, pullRequest } = BRANCHES[member.name] ?? {};
  return {
    ...primarySessionFixture,
    id: member.sessionId ?? `sess-${member.name}`,
    name: member.name,
    state: "active",
    branch,
    pull_request_lookup: branch
      ? { state: "ok", cause: "", observed_at: new Date(TEAM_NOW).toISOString(), stale: false }
      : null,
    working_dir: branch ? `~/work/${branch.replace("/", "-")}` : "~/work/browser",
    pull_request: pullRequest
      ? {
          provider: "github",
          number: pullRequest,
          url: `https://github.com/example/browser/pull/${pullRequest}`,
          state: member.state === "finished" ? "merged" : "open",
          draft: false,
          head_sha: "4c1f0e2",
          checks: { state: "passing", passed: 12, failed: 0, pending: 0, failed_names: [] },
          review_decision: "review_required",
          mergeable: "mergeable",
          ready_to_merge: false,
        }
      : null,
  };
}
