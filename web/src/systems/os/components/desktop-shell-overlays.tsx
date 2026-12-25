import { useSelector } from "@xstate/store-react";

import { deferComponent } from "@/lib/defer-component";
import type { AgentCreateScreenProps } from "@/systems/agent";

import { useOpenedOnce } from "../hooks/use-opened-once";
import { cmdPaletteExecutionStore } from "../stores/cmd-palette-execution-store";
import type { OsAboutDialogProps } from "./os-about-dialog";
import type { OsCommandPaletteProps } from "./os-command-palette";
import type { OsShortcutsDialogProps } from "./os-shortcuts-dialog";
import type { OsWorkspacesOverviewProps } from "./os-workspaces-overview";
import { ShellOverlayBoundary } from "./shell-overlay-boundary";

const DeferredAgentCreateScreen = deferComponent(() =>
  import("@/systems/agent/components/agent-create-screen").then(module => module.AgentCreateScreen)
);
const DeferredOsAboutDialog = deferComponent(() =>
  import("./os-about-dialog").then(module => module.OsAboutDialog)
);
const DeferredOsCommandPalette = deferComponent(() =>
  import("./os-command-palette").then(module => module.OsCommandPalette)
);
const DeferredOsShortcutsDialog = deferComponent(() =>
  import("./os-shortcuts-dialog").then(module => module.OsShortcutsDialog)
);
const DeferredOsWorkspacesOverview = deferComponent(() =>
  import("./os-workspaces-overview").then(module => module.OsWorkspacesOverview)
);

export function DesktopCommandPaletteHost(props: OsCommandPaletteProps) {
  const hasExecution = useSelector(
    cmdPaletteExecutionStore,
    snapshot => snapshot.context.entry !== null
  );
  if (!props.open && !hasExecution) return null;
  return (
    <ShellOverlayBoundary open={props.open} onClose={() => props.onOpenChange(false)}>
      <DeferredOsCommandPalette {...props} />
    </ShellOverlayBoundary>
  );
}

export function DesktopShortcutsDialogHost(props: OsShortcutsDialogProps) {
  if (!props.open) return null;
  return (
    <ShellOverlayBoundary onClose={() => props.onOpenChange(false)}>
      <DeferredOsShortcutsDialog {...props} />
    </ShellOverlayBoundary>
  );
}

export function DesktopAboutDialogHost(props: OsAboutDialogProps) {
  if (!props.open) return null;
  return (
    <ShellOverlayBoundary onClose={() => props.onOpenChange(false)}>
      <DeferredOsAboutDialog {...props} />
    </ShellOverlayBoundary>
  );
}

export function DesktopWorkspacesOverviewHost(props: OsWorkspacesOverviewProps) {
  if (!props.open) return null;
  return (
    <ShellOverlayBoundary onClose={() => props.onOpenChange(false)}>
      <DeferredOsWorkspacesOverview {...props} />
    </ShellOverlayBoundary>
  );
}

export function DesktopAgentCreateHost(props: AgentCreateScreenProps) {
  const opened = useOpenedOnce(props.open);
  if (!opened) return null;
  return (
    <ShellOverlayBoundary open={props.open} onClose={() => props.onOpenChange(false)}>
      <DeferredAgentCreateScreen {...props} />
    </ShellOverlayBoundary>
  );
}
