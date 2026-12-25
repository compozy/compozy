import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { MenubarContent, MenubarGroup, MenubarMenu, MenubarTrigger } from "@compozy/ui";
import { Command, FolderOpen } from "@compozy/ui/icons";

import { usePaletteRegistry } from "../../hooks/use-palette-registry";
import { dockApps, type OsAppDefinition } from "../../lib/app-registry";
import type { ResolvedPaletteCommand } from "../../lib/cmd-palette-types";
import { dockIconForApp } from "../../lib/os-dock-model";
import { DockIcon } from "../os-dock-icons";
import { MenubarCommandGroups } from "./menubar-command-groups";
import { MenubarCommandItem } from "./menubar-command-item";

export interface GoMenuProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Runs a registry command through the one dispatch seam. */
  onRun: (commandId: string) => void;
}

interface GoApp {
  app: OsAppDefinition;
  command: ResolvedPaletteCommand;
}

function GoAppCommands({ groups, onRun }: { groups: GoApp[][]; onRun: GoMenuProps["onRun"] }) {
  const reasonId = useId();
  const apps = groups.flat();
  const reason = apps[0]?.command.reason;
  const sharedReason =
    apps.length > 1 &&
    reason &&
    apps.every(({ command }) => !command.available && command.reason === reason);

  return (
    <MenubarGroup>
      {sharedReason ? (
        <span
          id={reasonId}
          className="block max-w-64 px-2.5 py-1 text-meta wrap-anywhere text-muted-foreground"
        >
          {reason}
        </span>
      ) : null}
      <MenubarCommandGroups
        groups={groups.map(group => ({
          id: group.map(({ app }) => app.id).join(","),
          content: group.map(({ app, command }) => (
            <MenubarCommandItem
              commandId={command.id}
              icon={<DockIcon name={dockIconForApp(app)} className="size-4" />}
              key={app.id}
              onRun={onRun}
              sharedReasonId={sharedReason ? reasonId : undefined}
            />
          )),
        }))}
      />
    </MenubarGroup>
  );
}

/**
 * Navigation menu. Groups and order mirror the dock strip exactly, so the two
 * ways to reach a surface teach the same map (recognition over recall). The
 * app rows themselves are `app.open.*` registry commands, so their availability
 * tracks the live client instead of a locally-computed flag.
 */
export function GoMenu({ open, onOpenChange, onRun }: GoMenuProps) {
  const locale = useLocale();
  const registry = usePaletteRegistry();
  const has = (commandId: string) => registry.byId.has(commandId);
  const dockGroups = dockApps().flatMap(group => {
    const commands = group.flatMap(app => {
      const command = registry.byId.get(`app.open.${app.id}`);
      return command ? [{ app, command }] : [];
    });
    return commands.length > 0 ? [commands] : [];
  });
  return (
    <MenubarMenu open={open} onOpenChange={onOpenChange}>
      <MenubarTrigger>{m.shell_go({}, { locale })}</MenubarTrigger>
      <MenubarContent align="start" data-testid="os-menu-go">
        <MenubarCommandGroups
          groups={[
            {
              id: "palette",
              content: has("palette.open") ? (
                <MenubarCommandItem
                  commandId="palette.open"
                  icon={<Command aria-hidden="true" />}
                  onRun={onRun}
                />
              ) : null,
            },
            {
              id: "apps",
              content:
                dockGroups.length > 0 ? <GoAppCommands groups={dockGroups} onRun={onRun} /> : null,
            },
            {
              id: "workspace",
              content: has("workspace.picker") ? (
                <MenubarCommandItem
                  commandId="workspace.picker"
                  icon={<FolderOpen aria-hidden="true" />}
                  onRun={onRun}
                />
              ) : null,
            },
          ]}
        />
      </MenubarContent>
    </MenubarMenu>
  );
}
