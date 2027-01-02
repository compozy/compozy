/** The permitted apps, one block for each agent in a project. */
import { useLocale } from "@compozy/i18n/react";
import { AppWindow, Plus, X } from "@compozy/ui/icons";

import { Button, Empty, Pill, PillGroup } from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import type { DraftLocale } from "../always-on-parity-shared/locale";
import { AppGlyph } from "./app-glyph";
import { ACTING, appName, APPS, NUMBERS, type Grant, type Holder } from "./apps";
import { DESKTOP_APPS_COPY, type Access } from "./copy";

/** After Stop, the agent uses no app until the person sends it a new message. */
export type Activity = "none" | "acting" | "waiting" | "stopped";

export function HolderGroups({
  holders,
  enabled,
  canAdd,
  activity,
  onAdd,
  onAccess,
  onRemove,
}: {
  holders: readonly Holder[];
  enabled: boolean;
  /** The list of installed apps comes from the desktop app. */
  canAdd: boolean;
  activity: Activity;
  onAdd: (holder?: string) => void;
  onAccess: (holder: string, app: string, access: Access) => void;
  onRemove: (holder: string, app: string) => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const shown = holders.filter(holder => holder.grants.length > 0);
  const add = (
    <Button
      disabled={!canAdd}
      onClick={() => onAdd()}
      size="sm"
      type="button"
      variant={shown.length === 0 ? "primary" : "secondary"}
    >
      <Plus aria-hidden="true" />
      {t.add}
    </Button>
  );
  if (shown.length === 0) {
    return (
      <SettingsGroup title={t.apps}>
        <Empty
          action={add}
          className="py-10"
          description={t.emptyBody}
          fill={false}
          icon={AppWindow}
          title={t.emptyTitle}
        />
      </SettingsGroup>
    );
  }
  return (
    <SettingsGroup action={add} bare description={enabled ? t.appsLine : t.appsOff} title={t.apps}>
      <div className="flex flex-col gap-3">
        {shown.map(holder => (
          <HolderBlock
            activity={holder.id === ACTING ? activity : "none"}
            canAdd={canAdd}
            enabled={enabled}
            holder={holder}
            key={holder.id}
            onAccess={(app, access) => onAccess(holder.id, app, access)}
            onAdd={() => onAdd(holder.id)}
            onRemove={app => onRemove(holder.id, app)}
          />
        ))}
      </div>
    </SettingsGroup>
  );
}

function HolderBlock({
  holder,
  enabled,
  canAdd,
  activity,
  onAdd,
  onAccess,
  onRemove,
}: {
  holder: Holder;
  enabled: boolean;
  canAdd: boolean;
  activity: Activity;
  onAdd: () => void;
  onAccess: (app: string, access: Access) => void;
  onRemove: (app: string) => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const { agent, project, grants } = holder;
  return (
    <section
      aria-label={t.agentIn(agent.label, project)}
      className="overflow-hidden rounded-lg bg-card shadow-card"
    >
      <header className="flex items-center gap-2.5 border-b border-line-soft py-2 ps-4 pe-2.5">
        <AgentAvatar appearance={agent.appearance} label={agent.label} quietIdle size={20} still />
        <h3 className="min-w-0 truncate text-body font-medium text-fg-strong">{agent.label}</h3>
        <span className="min-w-0 flex-1 truncate text-form-label text-subtle">{project}</span>
        <Button
          aria-label={t.addFor(agent.label)}
          disabled={!canAdd}
          onClick={onAdd}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <Plus aria-hidden="true" />
        </Button>
      </header>
      {activity === "stopped" ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-line-soft px-4 py-2.5">
          <p className="min-w-0 flex-1 basis-56 text-small-body text-pretty text-fg" role="status">
            {t.stoppedByYou(agent.label)}
          </p>
          <Button size="xs" type="button" variant="secondary">
            {t.openAgent(agent.label)}
          </Button>
        </div>
      ) : null}
      {grants.map(grant => (
        <GrantRow
          activity={grant.app === NUMBERS ? activity : "none"}
          enabled={enabled}
          grant={grant}
          key={grant.app}
          onAccess={access => onAccess(grant.app, access)}
          onRemove={() => onRemove(grant.app)}
        />
      ))}
    </section>
  );
}

function GrantRow({
  grant,
  enabled,
  activity,
  onAccess,
  onRemove,
}: {
  grant: Grant;
  enabled: boolean;
  activity: Activity;
  onAccess: (access: Access) => void;
  onRemove: () => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const locale: DraftLocale = useLocale() === "pt-BR" ? "pt-BR" : "en";
  const app = APPS.find(item => item.id === grant.app);
  if (!app) return null;
  const name = appName(app, locale);
  return (
    <SettingRow
      className="flex-nowrap py-2 pe-2.5"
      control={
        <div className="flex shrink-0 items-center gap-1.5">
          <AccessPicker
            disabled={!enabled}
            label={t.access(name)}
            onChange={onAccess}
            value={grant.access}
          />
          <Button
            aria-label={t.remove(name)}
            onClick={onRemove}
            size="icon-sm"
            type="button"
            variant="ghost"
          >
            <X aria-hidden="true" />
          </Button>
        </div>
      }
      label={
        <span className="flex items-center gap-2.5">
          <AppGlyph app={app} />
          <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
            <span className="min-w-0 wrap-anywhere">{name}</span>
            {activity === "none" || activity === "stopped" ? null : (
              <Pill form="plain" tone={activity === "acting" ? "info" : "neutral"}>
                <Pill.Dot />
                {activity === "acting" ? t.inUse : t.waits}
              </Pill>
            )}
          </span>
        </span>
      }
    />
  );
}

export function AccessPicker({
  label,
  value,
  disabled = false,
  onChange,
}: {
  label: string;
  value: Access;
  disabled?: boolean;
  onChange: (access: Access) => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  return (
    <PillGroup
      aria-label={label}
      items={(["read", "control"] as const).map(access => ({
        value: access,
        label: t.accessNames[access],
        disabled,
      }))}
      onChange={onChange}
      size="sm"
      value={value}
    />
  );
}
