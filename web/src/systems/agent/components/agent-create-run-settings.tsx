import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Clock3, Eye } from "@compozy/ui/icons";
import { useId, type ReactNode } from "react";

import {
  Button,
  CommandSelect,
  CommandSelectShell,
  CommandSelectTrigger,
  Eyebrow,
  FieldHeader,
  HelpTip,
  ImmutableIdentity,
  KindIcon,
  RadioCardGroup,
  providerKindIconRegistry,
} from "@compozy/ui";

import type { WorkspacePayload } from "@/systems/workspace";

import { AGENT_PLACE_LATER, type AgentCreateDialogDraft } from "../lib/agent-create-draft";
import { GLOBAL_SCOPE, agentLimitLine, type AgentInstanceCapacity } from "../lib/agent-instance";
import { agentPlaceLabel } from "../lib/agent-place";
import {
  AgentGlobalMark,
  AgentLaterMark,
  AgentLimitMeter,
  AgentPlaceList,
  AgentProjectMark,
} from "./agent-add-pickers";
import {
  AgentCreateRuntimeFields,
  type AgentCreateRuntimeFieldsProps,
} from "./agent-create-runtime-fields";

function PlaceMark({ place, label }: { place: string; label: string }) {
  if (place === GLOBAL_SCOPE) return <AgentGlobalMark />;
  if (place === AGENT_PLACE_LATER) return <AgentLaterMark />;
  return <AgentProjectMark name={label} />;
}

function WherePicker({
  value,
  onChange,
  workspaces,
  labelId,
}: {
  value: string;
  onChange: (next: string) => void;
  workspaces: readonly WorkspacePayload[];
  labelId: string;
}) {
  const locale = useLocale();

  const places = [{ id: GLOBAL_SCOPE, name: m.agent_user({}, { locale }) }, ...workspaces];
  const label = agentPlaceLabel(value, workspaces, locale);
  return (
    <CommandSelect key={value}>
      <CommandSelectTrigger
        aria-labelledby={labelId}
        className="h-button-lg rounded-pill border-transparent bg-card shadow-card hover:bg-selected"
        data-testid="agent-create-where"
        selected
      >
        <span className="flex min-w-0 flex-1 items-center gap-2.5">
          <PlaceMark label={label} place={value} />
          <span className="truncate text-small-body font-medium text-fg">{label}</span>
        </span>
      </CommandSelectTrigger>
      <CommandSelectShell inputPlaceholder={m.agent_search_projects({}, { locale })}>
        <AgentPlaceList
          laterValue={AGENT_PLACE_LATER}
          onChange={onChange}
          places={places}
          value={value}
        />
      </CommandSelectShell>
    </CommandSelect>
  );
}

function Labeled({
  id,
  label,
  help,
  helpLabel,
  children,
}: {
  id: string;
  label: string;
  help?: string;
  helpLabel?: string;
  children: ReactNode;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <FieldHeader>
        <Eyebrow id={id}>{label}</Eyebrow>
        {help ? (
          <HelpTip
            label={
              helpLabel ?? m.agent_about_value({ value: String(label.toLowerCase()) }, { locale })
            }
          >
            {help}
          </HelpTip>
        ) : null}
      </FieldHeader>
      {children}
    </div>
  );
}

function LimitCard({ capacity }: { capacity: AgentInstanceCapacity }) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-col gap-2 rounded-md bg-card p-3 shadow-card"
      data-testid="agent-create-limit"
    >
      <AgentLimitMeter capacity={capacity} />
      <p className="text-small-body text-muted-foreground">
        <span className="text-fg">{agentLimitLine(capacity, locale)}.</span>
        {m.agent_create_this_one_now_and_start_it_once({}, { locale })}
      </p>
    </div>
  );
}

function SignInNote({ provider, onSignIn }: { provider: string; onSignIn: () => void }) {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-3 rounded-md bg-card p-3 shadow-card">
      <p className="min-w-0 flex-1 text-small-body text-muted-foreground">
        <span className="text-fg">
          {provider}
          {m.agent_isnt_signed_in({}, { locale })}
        </span>
        {m.agent_so_it_cant_start_yet_sign_in_or({}, { locale })}
      </p>
      <Button onClick={onSignIn} size="sm" type="button" variant="secondary">
        {m.agent_sign_in({}, { locale })}
      </Button>
    </div>
  );
}

export interface AgentCreateRunSettingsProps extends AgentCreateRuntimeFieldsProps {
  instanceCapacity: AgentInstanceCapacity;
  signedOut: string | null;
  workspaces: readonly WorkspacePayload[];
}

/** The right rail: how it runs, where it works, and which model. */
export function AgentCreateRunSettings({
  instanceCapacity,
  signedOut,
  workspaces,
  ...runtime
}: AgentCreateRunSettingsProps) {
  const locale = useLocale();

  const { draft, onDraftChange, onOpenProviderSettings } = runtime;
  const ids = useId();
  const modeId = `${ids}-mode`;
  const whereId = `${ids}-where`;
  return (
    <>
      <div className="flex flex-col gap-2">
        <FieldHeader>
          <Eyebrow id={modeId}>{m.agent_how_it_works({}, { locale })}</Eyebrow>
          <HelpTip label={m.agent_about_always_on_and_on_demand({}, { locale })}>
            {`${m.agent_always_on_agents_check_in_on_a_schedule({}, { locale })} ${m.agent_heartbeat_meaning({}, { locale })}`}
          </HelpTip>
        </FieldHeader>
        <RadioCardGroup
          aria-labelledby={modeId}
          iconWellSize="lg"
          onValueChange={kind => onDraftChange({ ...draft, kind })}
          options={[
            {
              value: "on_demand",
              title: m.agent_on_demand({}, { locale }),
              icon: Clock3,
              "data-testid": "agent-create-kind-on-demand",
            },
            {
              value: "always_on",
              title: m.agent_always_on({}, { locale }),
              icon: Eye,
              "data-testid": "agent-create-kind-always-on",
            },
          ]}
          value={draft.kind}
        />
      </div>
      {draft.kind === "always_on" ? (
        <Labeled
          help={m.agent_user_runs_personal_watches_without_needing_a_project({}, { locale })}
          helpLabel={m.agent_about_user_and_project_places({}, { locale })}
          id={whereId}
          label={m.agent_where_it_works({}, { locale })}
        >
          {instanceCapacity.reached ? (
            <LimitCard capacity={instanceCapacity} />
          ) : (
            <WherePicker
              labelId={whereId}
              onChange={place => onDraftChange({ ...draft, place })}
              value={draft.place}
              workspaces={workspaces}
            />
          )}
        </Labeled>
      ) : null}
      <div className="flex min-w-0 flex-col gap-2">
        <AgentCreateRuntimeFields {...runtime} />
        {signedOut ? <SignInNote onSignIn={onOpenProviderSettings} provider={signedOut} /> : null}
      </div>
    </>
  );
}

function Fact({ mark, children }: { mark: ReactNode; children: ReactNode }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      {mark}
      <span className="min-w-0 truncate">{children}</span>
    </span>
  );
}

const FACT_ICON = "size-4 shrink-0 text-muted-foreground";

/** The same facts as the choices above, for an agent the screen no longer edits. */
export function AgentCreateRunFacts({
  draft,
  workspaces,
}: {
  draft: AgentCreateDialogDraft;
  workspaces: readonly WorkspacePayload[];
}) {
  const locale = useLocale();

  const stays = draft.kind === "always_on";
  const ModeIcon = stays ? Eye : Clock3;
  const place = agentPlaceLabel(draft.place, workspaces, locale);
  return (
    <ImmutableIdentity
      className="[&>div]:items-center"
      rows={[
        {
          label: m.agent_how_it_works({}, { locale }),
          value: (
            <Fact mark={<ModeIcon aria-hidden="true" className={FACT_ICON} />}>
              {stays ? m.agent_always_on({}, { locale }) : m.agent_on_demand({}, { locale })}
            </Fact>
          ),
        },
        ...(stays
          ? [
              {
                label: m.agent_where_it_works({}, { locale }),
                value: <Fact mark={<PlaceMark label={place} place={draft.place} />}>{place}</Fact>,
              },
            ]
          : []),
        ...(draft.provider
          ? [
              {
                label: m.agent_model({}, { locale }),
                value: (
                  <Fact
                    mark={
                      <KindIcon
                        className="shrink-0"
                        kind={draft.provider}
                        registry={providerKindIconRegistry}
                        size="sm"
                        tone="default"
                      />
                    }
                  >
                    {draft.model || draft.provider}
                  </Fact>
                ),
              },
            ]
          : []),
      ]}
    />
  );
}
