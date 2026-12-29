import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** The agent's header: who it is, edited in place, and what it's doing right now. */
import { Folder, UserRound } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Pill, StatusDot, type AgentAvatarAppearance, type AgentAvatarState } from "@compozy/ui";

import type { AgentIdentityPatch } from "../../lib/agent-create-identity";
import { GLOBAL_SCOPE } from "../../lib/agent-instance";
import type { LooksInUse } from "../../lib/agent-look-model";
import { AGENT_STATE_DOT } from "../../lib/agent-team";
import { AgentAvatarEditor, AgentInlineText } from "./agent-identity-editor";

export interface AgentHeroIdentity {
  name: string;
  label: string;
  description: string;
  appearance: AgentAvatarAppearance;
  /** The definition is always-on, so its look has a body. */
  hasBody?: boolean;
  /** The looks of the other agents of the profile. */
  looksInUse?: LooksInUse;
  provider: string | null;
  alwaysOn: boolean;
  owner?: string;
  readOnly: boolean;
}

export function AgentProfileHero({
  identity,
  state,
  line,
  action,
  singlePlace = null,
  onSave,
}: {
  identity: AgentHeroIdentity;
  state: AgentAvatarState;
  line: string;
  action: ReactNode;
  /** Shown as a compact scope badge when an always-on agent runs in one place. */
  singlePlace?: { scope: string; label: string } | null;
  onSave: (patch: AgentIdentityPatch) => void;
}) {
  const locale = useLocale();

  const { readOnly } = identity;
  const live = state === "working" || state === "needs-you";
  return (
    <header
      className="flex flex-wrap items-center gap-x-5 gap-y-3"
      data-testid="agent-profile-hero"
    >
      <AgentAvatarEditor
        appearance={identity.appearance}
        hasBody={identity.hasBody}
        label={identity.label}
        looksInUse={identity.looksInUse}
        name={identity.name}
        onSave={appearance => onSave({ appearance })}
        provider={identity.provider}
        readOnly={readOnly}
        size={80}
        state={state}
      />
      <div className="flex min-w-0 flex-1 basis-52 flex-col gap-1">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <h2 className="flex min-w-0 flex-col">
            <AgentInlineText
              label={m.agent_name({}, { locale })}
              max={80}
              onSave={display_name => onSave({ display_name })}
              readOnly={readOnly}
              required
              textClassName="text-ui-title-lg font-medium text-fg"
              value={identity.label}
            />
          </h2>
          <Pill data-testid="agent-profile-kind" size="sm" tone="neutral">
            {identity.alwaysOn
              ? m.agent_always_on({}, { locale })
              : m.agent_on_demand({}, { locale })}
          </Pill>
          {identity.alwaysOn && singlePlace ? (
            <Pill data-testid="profile-1to1-place-badge" size="sm" tone="info">
              {singlePlace.scope === GLOBAL_SCOPE ? (
                <UserRound aria-hidden="true" className="size-3" />
              ) : (
                <Folder aria-hidden="true" className="size-3" />
              )}
              {m.agent_working_in({}, { locale })}
              {singlePlace.label}
            </Pill>
          ) : null}
          {identity.owner ? (
            <Pill
              className="h-auto max-w-full whitespace-normal wrap-anywhere leading-snug"
              form="plain"
              size="sm"
            >
              {m.agent_from({}, { locale })}
              {identity.owner}
            </Pill>
          ) : null}
        </div>
        <AgentInlineText
          label={m.agent_description({}, { locale })}
          max={280}
          multiline
          onSave={description => onSave({ description })}
          placeholder={m.agent_add_what_it_does({}, { locale })}
          readOnly={readOnly}
          textClassName="text-body text-muted-foreground"
          value={identity.description}
        />
        <p
          className={`flex items-center gap-2 wrap-anywhere text-body ${live ? "text-fg" : "text-muted-foreground"}`}
          data-testid="agent-profile-now"
        >
          <StatusDot size="sm" tone={AGENT_STATE_DOT[state] ?? "faint"} />
          {line}
        </p>
      </div>
      <div className="flex max-w-full flex-wrap items-center gap-2">{action}</div>
    </header>
  );
}
