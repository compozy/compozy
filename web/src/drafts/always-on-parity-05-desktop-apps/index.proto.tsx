import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useEffect, useState } from "react";

import { Skeleton } from "@compozy/ui";

import { SettingsGroup } from "@/systems/settings/components/settings-group";

import { DraftLanguage } from "../always-on-parity-shared/locale";
import { ASSISTANT } from "../always-on-parity-shared/world";
import { ActivityStrip } from "./activity-strip";
import { AddAppDialog } from "./add-app-dialog";
import { ACTING, HOLDERS } from "./apps";
import type { Access } from "./copy";
import { HolderGroups, type Activity } from "./holders";
import { SettingsShell } from "./settings-shell";
import { ReadinessAlert, StatusGroup, type Readiness } from "./status";

export const meta = definePrototype({
  title: "Desktop apps",
  spec: "always-on-parity",
  surface: "Settings, Desktop apps (S32)",
  route: "/settings/desktop-apps",
  states: [
    { id: "ready", label: "Ready, with apps for three agents" },
    { id: "add-app", label: "Add an app for one agent" },
    { id: "refused", label: "Apps that no agent can use, with the reason" },
    { id: "acting", label: "An agent uses an app now" },
    { id: "person-active", label: "You use the computer, so the agent waits" },
    { id: "stopped-by-person", label: "You stopped the agent, until your next message" },
    { id: "permission-missing", label: "A system permission is missing" },
    { id: "driver-stopped", label: "The control of the apps stopped" },
    { id: "app-required", label: "The desktop app is closed" },
    { id: "update-required", label: "The desktop app needs an update" },
    { id: "empty", label: "On, and no app is permitted yet" },
    { id: "off", label: "Off, with saved permissions" },
    { id: "loading", label: "Loading" },
  ],
});

const READINESS: Record<string, Readiness> = {
  "permission-missing": "permission-missing",
  "driver-stopped": "stopped",
  "app-required": "app-required",
  "update-required": "update-required",
};

const ACTIVITY: Record<string, Activity> = {
  acting: "acting",
  "person-active": "waiting",
  "stopped-by-person": "stopped",
};

function DesktopApps({ state }: { state: string }) {
  const [enabled, setEnabled] = useState(state !== "off");
  const [readiness, setReadiness] = useState<Readiness>(READINESS[state] ?? "ready");
  const [activity, setActivity] = useState<Activity>(ACTIVITY[state] ?? "none");
  const [adding, setAdding] = useState<string | null>(
    state === "add-app" || state === "refused" ? ACTING : null
  );
  const [holders, setHolders] = useState(
    state === "empty" ? HOLDERS.map(holder => ({ ...holder, grants: [] })) : HOLDERS
  );

  useEffect(() => {
    if (state !== "refused") return;
    // After the dialog gives the focus to its first field, which also scrolls.
    const timer = window.setTimeout(() => {
      const list = document.querySelector<HTMLElement>('[data-focus="refused"]');
      const body = list?.closest<HTMLElement>('[data-slot="entity-dialog-body"]');
      if (list && body) body.scrollTop = list.offsetTop - body.offsetTop;
    }, 120);
    return () => window.clearTimeout(timer);
  }, [state]);

  const setAccess = (holderId: string, app: string, access: Access | null) =>
    setHolders(current =>
      current.map(holder => {
        if (holder.id !== holderId) return holder;
        const known = holder.grants.some(grant => grant.app === app);
        if (access === null) {
          return { ...holder, grants: holder.grants.filter(grant => grant.app !== app) };
        }
        return {
          ...holder,
          grants: known
            ? holder.grants.map(grant => (grant.app === app ? { app, access } : grant))
            : [...holder.grants, { app, access }],
        };
      })
    );

  const canAdd = enabled && readiness !== "app-required" && readiness !== "update-required";

  return (
    <SettingsShell
      overlay={
        <>
          {adding ? (
            <AddAppDialog
              holders={holders}
              initialHolder={adding}
              initialQuery=""
              onAccess={setAccess}
              onClose={() => setAdding(null)}
            />
          ) : null}
          {!enabled || activity === "none" || activity === "stopped" ? null : (
            <ActivityStrip
              agent={ASSISTANT}
              app="Numbers"
              onStop={() => setActivity("stopped")}
              waiting={activity === "waiting"}
            />
          )}
        </>
      }
    >
      {state === "loading" ? (
        <LoadingGroups />
      ) : (
        <>
          <StatusGroup
            enabled={enabled}
            onEnabled={setEnabled}
            onOpenSettings={() => setReadiness("ready")}
            readiness={readiness}
          />
          {enabled ? (
            <ReadinessAlert onUpdate={() => setReadiness("ready")} readiness={readiness} />
          ) : null}
          <HolderGroups
            activity={enabled ? activity : "none"}
            canAdd={canAdd}
            enabled={enabled}
            holders={holders}
            onAccess={setAccess}
            onAdd={holder => setAdding(holder ?? ACTING)}
            onRemove={(holder, app) => setAccess(holder, app, null)}
          />
        </>
      )}
    </SettingsShell>
  );
}

function LoadingGroups() {
  return (
    <div aria-busy="true" className="flex flex-col gap-6">
      {[3, 4].map(rows => (
        <SettingsGroup key={rows}>
          {Array.from({ length: rows }, (_, row) => (
            <div
              className="flex min-h-setting-row items-center gap-3 border-t border-line-soft px-4 py-3 first:border-t-0"
              key={row}
            >
              {rows === 4 ? <Skeleton className="size-7 shrink-0" /> : null}
              <Skeleton className="h-4 w-2/5" />
              <Skeleton className="ms-auto h-5 w-20" />
            </div>
          ))}
        </SettingsGroup>
      ))}
    </div>
  );
}

export default function DesktopAppsDraft({ state }: PrototypeProps) {
  return (
    <DraftLanguage>
      <DesktopApps key={state} state={state} />
    </DraftLanguage>
  );
}
