import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";

import { AgentMark } from "@/systems/agent";

import { useHolderName } from "../hooks/use-holder-name";
import type { NativeAppHolderGrants } from "../lib/holders";
import type { NativeAppActivity, NativeAppHolder, StoppedNativeAppRun } from "../types";
import { NativeAppGrantRow } from "./native-app-grant-row";
import { NativeAppStoppedLine } from "./native-app-stopped-line";

export interface NativeAppHolderBlockProps {
  profile: string;
  holder: NativeAppHolderGrants;
  enabled: boolean;
  /** The desktop app supplies the list of installed apps. */
  canAdd: boolean;
  activity: NativeAppActivity | null;
  stopped: readonly StoppedNativeAppRun[];
  onAdd: (holder: NativeAppHolder) => void;
}

/** One agent in one project, with each app that it can use there. */
export function NativeAppHolderBlock({
  profile,
  holder,
  enabled,
  canAdd,
  activity,
  stopped,
  onAdd,
}: NativeAppHolderBlockProps) {
  const locale = useLocale();
  const { agent, project } = useHolderName(profile, holder);
  return (
    <section
      aria-label={m.desktop_apps_agent_in({ agent: agent.label, project }, { locale })}
      className="overflow-hidden rounded-lg bg-card shadow-card"
      data-testid="desktop-apps-holder"
      tabIndex={-1}
    >
      <header className="flex items-center gap-2.5 border-b border-line-soft py-2 ps-4 pe-2.5">
        <AgentMark appearance={agent.appearance} label={agent.label} quietIdle size={20} />
        <h3 className="min-w-0 truncate text-body font-medium text-fg-strong">{agent.label}</h3>
        <span className="min-w-0 flex-1 truncate text-form-label text-subtle">{project}</span>
        <Button
          aria-label={m.desktop_apps_add_for({ agent: agent.label }, { locale })}
          disabled={!canAdd}
          onClick={() => onAdd({ agentName: holder.agentName, workspaceId: holder.workspaceId })}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <Plus aria-hidden="true" />
        </Button>
      </header>
      {stopped.map(run => (
        <NativeAppStoppedLine
          className="border-b border-line-soft"
          key={run.session_id}
          profile={profile}
          run={run}
        />
      ))}
      {holder.grants.map(grant => (
        <NativeAppGrantRow
          activity={activity?.app_id === grant.app_id ? activity : null}
          enabled={enabled}
          grant={grant}
          holder={holder}
          key={grant.app_id}
          profile={profile}
        />
      ))}
    </section>
  );
}
