/** Each place of the app that shows an agent, with the component of the product. */
import type { ReactNode } from "react";

import { Command } from "@compozy/ui";
import type { AgentAvatarState } from "@compozy/client-core/identity";

import { AgentCommandList } from "@/systems/agent/components/agent-command-list";
import { ToastFrame } from "@/systems/os/components/attention-toast-frame";
import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";
import { SessionBoardCardView } from "@/systems/session/components/session-board/session-board-card-view";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { SessionMessageCard } from "@/systems/session/components/session-messages/session-message-card";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";

import { BodyFigure } from "../agent-avatars-shared/bodies/figure";
import { bodyOf } from "../agent-avatars-shared/bodies/library";
import { MOODS } from "../agent-avatars-shared/chooser/moods";
import { MOOD_OF_STATE } from "../agent-avatars-shared/contract";
import { LookAvatar } from "../agent-avatars-shared/library/avatar";
import { AGENT_STATE_LABEL } from "../always-on-agents-shared/agent-state";
import { AlwaysOnRow } from "../always-on-agents-shared/always-on-row";
import { SCOPE_LABEL } from "../always-on-agents-shared/fixtures";
import { leaf } from "../window-tabs-shared/model";
import { OsTab } from "../window-tabs-shared/os-tab";
import { CAST_LISTED, appearanceOf, type CastAgent } from "./cast";
import { CATALOG, sessionOf } from "./cast-sessions";

const nothing = () => undefined;
const ACTIONS = sessionLifecycleActionsFixture();

export function ListRow({ agent }: { agent: CastAgent }) {
  const session = sessionOf(agent);
  return (
    <div className="rounded-md bg-sunken p-1">
      <SessionListRowView
        onSelect={nothing}
        preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
        runtime={boardRuntimeFixture(session)}
        session={session}
        sessionActions={ACTIONS}
        showActions={false}
        testIdPrefix={`avatars-${agent.name}`}
      />
    </div>
  );
}

export function IconSeat({ agent }: { agent: CastAgent }) {
  const listed = CAST_LISTED.find(one => one.name === agent.name)!;
  return (
    <div className="rounded-md bg-sunken p-1">
      <AlwaysOnRow
        className="justify-center"
        instances={[
          {
            id: agent.name,
            agent: listed,
            scope: agent.scope,
            state: agent.state,
            nextCheck: "in 26m",
          },
        ]}
      />
    </div>
  );
}

const SIGNAL: Partial<Record<AgentAvatarState, "running" | "attention" | "failed">> = {
  working: "running",
  "needs-you": "attention",
  failed: "failed",
};

export function Tab({ agent }: { agent: CastAgent }) {
  return (
    <div className="flex h-10 items-center rounded-md bg-rail px-1.5">
      <OsTab
        tab={{ id: agent.name, root: leaf(agent.name) }}
        windows={{
          [agent.name]: {
            id: agent.name,
            app: "sessions",
            title: agent.label,
            signal: SIGNAL[agent.state],
            mark: (
              <LookAvatar
                aria-hidden="true"
                label={agent.label}
                look={agent.look}
                quietIdle
                size={16}
                spriteUrl={profileSpriteUrl}
                state="unknown"
              />
            ),
          },
        }}
      />
    </div>
  );
}

export function BoardCard({ agent }: { agent: CastAgent }) {
  const session = sessionOf(agent);
  return (
    <SessionBoardCardView
      onOpen={nothing}
      runtime={boardRuntimeFixture(session)}
      session={session}
    />
  );
}

/** The head of the panel beside the map, as in `fleet-view-shared/chrome/session-panel`. */
export function PanelHead({ agent }: { agent: CastAgent }) {
  return (
    <div className="flex items-center gap-3 rounded-md border border-line bg-canvas px-3 py-2.5">
      <LookAvatar
        label={agent.label}
        look={agent.look}
        provider={agent.provider}
        quietIdle
        size={40}
        spriteUrl={profileSpriteUrl}
        state={agent.state}
      />
      <div className="min-w-0 flex-1">
        <p className="truncate text-card-title font-medium text-fg-strong">{agent.label}</p>
        <p className="truncate text-meta text-muted-foreground">
          {`${AGENT_STATE_LABEL[agent.state]} · ${SCOPE_LABEL(agent.scope)}`}
        </p>
      </div>
    </div>
  );
}

export function MessageCard({ agent }: { agent: CastAgent }) {
  return (
    <SessionMessageCard
      delivery={null}
      replyRequested={false}
      sender={{
        sessionId: `main-${agent.name}`,
        workspaceId: "ws-1",
        title: agent.label,
        agentName: agent.name,
        provider: agent.provider,
        alwaysOn: { label: agent.label, appearance: appearanceOf(agent) },
      }}
      timestampMs={null}
    >
      {agent.now}
    </SessionMessageCard>
  );
}

export function Toast({ agent }: { agent: CastAgent }) {
  return (
    <ToastFrame
      body={agent.now}
      mark={
        <LookAvatar
          label={agent.label}
          look={agent.look}
          quietIdle
          size={32}
          spriteUrl={profileSpriteUrl}
          state={agent.state}
          surfaceClassName="ring-popover"
        />
      }
      meta={SCOPE_LABEL(agent.scope)}
      onActivate={nothing}
      testId={`avatars-toast-${agent.name}`}
      title={agent.label}
    />
  );
}

export function Picker({ agent }: { agent: CastAgent }) {
  return (
    <Command
      // One row in a list of one: nothing is active before the owner moves to it.
      className="h-auto rounded-md bg-popover shadow-pop"
      value="none"
    >
      <AgentCommandList
        agents={CATALOG.filter(one => one.name === agent.name)}
        isSelected={() => false}
        onSelect={nothing}
        showProvider={false}
      />
    </Command>
  );
}

export function Plate({ children }: { children: ReactNode }) {
  return (
    <span className="flex max-w-full items-center gap-1.5 truncate rounded-full bg-elevated px-2 py-0.5 text-meta font-medium text-fg shadow-card">
      {children}
    </span>
  );
}

export function OnMap({ agent }: { agent: CastAgent }) {
  const mood = MOODS.find(one => one.mood === MOOD_OF_STATE[agent.state]) ?? MOODS[0]!;
  return (
    <div className="flex flex-col items-center gap-1 rounded-md bg-sunken pt-2 pb-2.5">
      <BodyFigure
        body={bodyOf(agent.body.body)}
        color={agent.body.color}
        light={mood.light}
        look={agent.look}
        pose={mood.pose}
        size={124}
      />
      <Plate>{agent.label}</Plate>
    </div>
  );
}
