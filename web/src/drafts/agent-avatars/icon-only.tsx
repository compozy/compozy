/** Only the marks, without names: agents of all kinds, and sessions that have only a logo. */
import { useState } from "react";

import {
  KindIcon,
  StatusDot,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  providerKindIconRegistry,
  type StatusDotTone,
} from "@compozy/ui";
import type { AgentAvatarState } from "@compozy/client-core/identity";

import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

import type { AgentLook, CharacterId } from "../agent-avatars-shared/contract";
import { LookAvatar } from "../agent-avatars-shared/library/avatar";
import { AGENT_STATE_LABEL } from "../always-on-agents-shared/agent-state";
import { CAST } from "./cast";

type Provider = "claude" | "codex" | "gemini";
type Mark =
  | { kind: "agent"; name: string; look: AgentLook }
  | { kind: "session"; name: string; provider: Provider };

const SIZES = [16, 20, 24] as const;
const STATES = ["working", "needs-you", "failed", "paused", "idle"] as const;

const cat: CharacterId = "animals/cat";
const AGENTS: readonly Mark[] = [
  ...CAST.slice(0, 3),
  { name: "Docs Keeper", look: { avatar: "character", character: cat } as const },
  ...CAST.slice(3),
].map(one => ({
  kind: "agent",
  name: "label" in one ? one.label : one.name,
  look: one.look,
}));

const SESSIONS: readonly Mark[] = [
  { kind: "session", name: "Fix the login redirect", provider: "claude" },
  { kind: "session", name: "Rebase attachment lifecycle", provider: "codex" },
  { kind: "session", name: "Read the pricing docs", provider: "gemini" },
];

const [orchestrator, triage, reviewer, docs, general, release, scout] = AGENTS as [
  Mark,
  Mark,
  Mark,
  Mark,
  Mark,
  Mark,
  Mark,
];
const [login, rebase, pricing] = SESSIONS as [Mark, Mark, Mark];

/** A list as it is in the day: agents and sessions are mixed. */
const LIST: readonly { mark: Mark; state: AgentAvatarState }[] = [
  { mark: triage, state: "needs-you" },
  { mark: login, state: "needs-you" },
  { mark: orchestrator, state: "working" },
  { mark: rebase, state: "working" },
  { mark: general, state: "working" },
  { mark: pricing, state: "working" },
  { mark: docs, state: "idle" },
  { mark: { ...login, name: "Session List density" }, state: "failed" },
  { mark: reviewer, state: "failed" },
  { mark: { ...rebase, name: "Release notes" }, state: "idle" },
  { mark: release, state: "paused" },
  { mark: { ...login, name: "Mobile sheet" }, state: "idle" },
  { mark: scout, state: "idle" },
];

const DOT: Partial<Record<AgentAvatarState, StatusDotTone>> = {
  working: "success",
  failed: "destructive",
  paused: "faint",
};

/** A session: the logo of its provider without a plate, and the state marks of the avatars. */
function SessionMark({
  provider,
  state,
  size,
  surface,
}: {
  provider: Provider;
  state: AgentAvatarState;
  size: number;
  surface: string;
}) {
  const logo = Math.round(size * 0.8);
  const dot = DOT[state];
  return (
    <span className="relative grid place-items-center" style={{ height: size, width: size }}>
      <KindIcon
        aria-hidden="true"
        className="data-[kind=codex]:[&_svg]:scale-140"
        kind={provider}
        registry={providerKindIconRegistry}
        style={{ height: logo, width: logo }}
        tone="muted"
      />
      {state === "needs-you" ? (
        <svg
          aria-hidden="true"
          className="absolute -top-0.5 -right-0.5 text-attn"
          height="8"
          viewBox="0 0 12 12"
          width="8"
        >
          <path
            d="M6 2.5 10 9.5H2Z"
            fill="currentColor"
            stroke="currentColor"
            strokeLinejoin="round"
            strokeWidth="3"
          />
        </svg>
      ) : null}
      {dot ? (
        <span className={cn("absolute -top-0.5 -right-0.5 grid rounded-full ring-1", surface)}>
          <StatusDot size="sm" tone={dot} />
        </span>
      ) : null}
    </span>
  );
}

function OneMark({
  mark,
  state,
  size,
  surface,
}: {
  mark: Mark;
  state: AgentAvatarState;
  size: number;
  surface: string;
}) {
  if (mark.kind === "session") {
    return <SessionMark provider={mark.provider} size={size} state={state} surface={surface} />;
  }
  return (
    <LookAvatar
      label={mark.name}
      look={mark.look}
      quietIdle
      size={size}
      spriteUrl={profileSpriteUrl}
      state={state}
      surfaceClassName={surface}
    />
  );
}

/** The collapsed Session List. The name is in the tooltip. */
function Rail({ size }: { size: number }) {
  const [current, setCurrent] = useState(2);
  return (
    <div className="flex flex-col items-center gap-2">
      <h2 className="text-meta text-muted-foreground tabular-nums">{`${size} px`}</h2>
      <nav
        aria-label={`Sessions, ${size} px`}
        className="flex flex-col items-center gap-0.5 rounded-lg border border-line bg-sunken p-1.5"
      >
        {LIST.map(({ mark, state }, at) => (
          <Tooltip key={mark.name}>
            <TooltipTrigger
              render={
                <button
                  aria-current={at === current ? "true" : undefined}
                  aria-label={`${mark.name}, ${AGENT_STATE_LABEL[state]}`}
                  className={cn(
                    "grid size-10 cursor-pointer place-items-center rounded-md outline-none hover:bg-hover focus-visible:shadow-focus-ring",
                    at === current && "bg-selected"
                  )}
                  onClick={() => setCurrent(at)}
                  type="button"
                />
              }
            >
              <OneMark
                mark={mark}
                size={size}
                state={state}
                surface={at === current ? "ring-selected" : "ring-sunken"}
              />
            </TooltipTrigger>
            <TooltipContent side="right">{`${mark.name} · ${AGENT_STATE_LABEL[state]}`}</TooltipContent>
          </Tooltip>
        ))}
      </nav>
    </div>
  );
}

function StateTable({ size }: { size: number }) {
  return (
    <section aria-label={`${size} px`} className="flex min-w-0 flex-col">
      <div className="grid grid-cols-[4.75rem_minmax(0,7fr)_minmax(0,3fr)] items-baseline gap-x-2 border-b border-line pb-2">
        <h2 className="text-small-body font-medium text-fg-strong tabular-nums">{`${size} px`}</h2>
        <span className="text-meta text-muted-foreground">Agents</span>
        <span className="text-meta text-muted-foreground">Sessions</span>
      </div>
      {STATES.map(state => (
        <div
          className="grid h-12 grid-cols-[4.75rem_minmax(0,7fr)_minmax(0,3fr)] items-center gap-x-2 border-b border-line-soft last:border-0"
          key={state}
        >
          <h3 className="text-small-body text-fg-2">{AGENT_STATE_LABEL[state]}</h3>
          {[AGENTS, SESSIONS].map((marks, group) => (
            <div
              className="grid items-center"
              // Two groups, always in this order.
              // oxlint-disable-next-line react/no-array-index-key
              key={group}
              style={{ gridTemplateColumns: `repeat(${marks.length}, minmax(0, 1fr))` }}
            >
              {marks.map(mark => (
                <OneMark
                  key={mark.name}
                  mark={mark}
                  size={size}
                  state={state}
                  surface="ring-canvas"
                />
              ))}
            </div>
          ))}
        </div>
      ))}
    </section>
  );
}

export function IconOnlySheet() {
  return (
    <main className="relative h-dvh overflow-y-auto bg-canvas text-fg">
      <h1 className="sr-only">Only the marks</h1>
      <div className="mx-auto flex max-w-5xl items-start justify-center gap-16 px-6 py-5 max-[900px]:flex-col max-[900px]:items-center max-[900px]:gap-8 max-[900px]:px-4">
        <div className="flex shrink-0 gap-4">
          {SIZES.map(size => (
            <Rail key={size} size={size} />
          ))}
        </div>
        <div className="flex w-full min-w-0 flex-1 flex-col gap-5">
          {SIZES.map(size => (
            <StateTable key={size} size={size} />
          ))}
        </div>
      </div>
    </main>
  );
}
