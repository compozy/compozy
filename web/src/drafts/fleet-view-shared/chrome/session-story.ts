/** The turns of the session panel, written from the session's own words. */
import type { ToolCallStatus } from "@compozy/ui";

import type { FleetSession, FleetSnapshot } from "../contract";
import { answersOf } from "../stage/answers";
import { childrenOf, originOf } from "../data/selectors";

export interface StoryTool {
  id: string;
  verb: string;
  object: string;
  status: ToolCallStatus;
}

export interface SessionStory {
  /** Who gave the work: the owner, or the session that started this one. */
  from: string | null;
  request: string;
  plan: string;
  tools: readonly StoryTool[];
  result: string | null;
}

const SUMMARY: Partial<Record<FleetSession["state"], string>> = {
  done: "The work is finished.",
  failed: "The last step failed.",
  idle: "Ready for the next request.",
};

/** The command that a question is about, for the questions that name one. */
const SUBJECTS: readonly (readonly [RegExp, string])[] = [
  [/react-hook-form/, "bun add react-hook-form@7.62"],
  [/exports folder/, "rm -r ./exports"],
  [/pull request/, "git push -u origin HEAD"],
  [/migration on staging/, "bun run db:migrate --env staging"],
];

export function questionSubject(question: string): string | null {
  return SUBJECTS.find(([pattern]) => pattern.test(question))?.[1] ?? null;
}

export function storyOf(
  snapshot: FleetSnapshot,
  session: FleetSession,
  answer: boolean | null
): SessionStory {
  const origin = originOf(snapshot, session);
  const children = childrenOf(snapshot, session.id);
  const from =
    origin.kind === "here" || origin.kind === "elsewhere"
      ? origin.parent.title
      : origin.kind === "unknown"
        ? "Another session"
        : null;
  const started = children.map(child => ({
    id: child.id,
    verb: "Started",
    object: child.title,
    status: "success" as const,
  }));
  const plan =
    children.length > 0
      ? "I split the work and started a session for each part."
      : session.alwaysOn
        ? "I look at what changed since the last check."
        : `I start with the files of \`${session.project}\`.`;
  const tools: StoryTool[] = [
    { id: "read", verb: "Read", object: `${session.project}/README.md`, status: "success" },
    { id: "status", verb: "Ran", object: "git status --short", status: "success" },
    ...started.slice(0, 4),
  ];
  if (session.state === "failed") {
    tools.push({ id: "failure", verb: "Ran", object: session.activity, status: "failed" });
  }
  const asked = session.question ?? null;
  if (answer !== null) {
    tools.push({
      id: "answer",
      verb: session.answers ? "You chose" : answer ? "Allowed" : "Declined",
      object: session.answers ? answersOf(session)[answer ? 0 : 1] : "Your answer",
      status: answer || session.answers ? "success" : "declined",
    });
  }
  const rests = session.alwaysOn !== undefined && session.state === "idle";
  const said = asked !== null || rests ? session.activity : (SUMMARY[session.state] ?? null);
  return {
    from: session.alwaysOn ? "Scheduled check" : from,
    request: session.alwaysOn ? "Look for new work." : session.title,
    plan,
    tools,
    result: said,
  };
}
