import { useSelector } from "@xstate/store-react";
import { lazy, Suspense } from "react";

import type { AgentCreateScreenProps } from "@/systems/agent";

import { useOpenedOnce } from "../hooks/use-opened-once";
import { cmdPaletteExecutionStore } from "../stores/cmd-palette-execution-store";
import type { OsAboutDialogProps } from "./os-about-dialog";
import type { OsCommandPaletteProps } from "./os-command-palette";
import type { OsShortcutsDialogProps } from "./os-shortcuts-dialog";
import type { OsWorkspacesOverviewProps } from "./os-workspaces-overview";

const LazyAgentCreateScreen = lazy(() =>
  import("@/systems/agent/components/agent-create-screen").then(module => ({
    default: module.AgentCreateScreen,
  }))
);
const LazyOsAboutDialog = lazy(() =>
  import("./os-about-dialog").then(module => ({ default: module.OsAboutDialog }))
);
const LazyOsCommandPalette = lazy(() =>
  import("./os-command-palette").then(module => ({ default: module.OsCommandPalette }))
);
const LazyOsShortcutsDialog = lazy(() =>
  import("./os-shortcuts-dialog").then(module => ({ default: module.OsShortcutsDialog }))
);
const LazyOsWorkspacesOverview = lazy(() =>
  import("./os-workspaces-overview").then(module => ({ default: module.OsWorkspacesOverview }))
);

export function DesktopCommandPaletteHost(props: OsCommandPaletteProps) {
  const hasExecution = useSelector(
    cmdPaletteExecutionStore,
    snapshot => snapshot.context.entry !== null
  );
  if (!props.open && !hasExecution) return null;
  return (
    <Suspense fallback={null}>
      <LazyOsCommandPalette {...props} />
    </Suspense>
  );
}

export function DesktopShortcutsDialogHost(props: OsShortcutsDialogProps) {
  if (!props.open) return null;
  return (
    <Suspense fallback={null}>
      <LazyOsShortcutsDialog {...props} />
    </Suspense>
  );
}

export function DesktopAboutDialogHost(props: OsAboutDialogProps) {
  if (!props.open) return null;
  return (
    <Suspense fallback={null}>
      <LazyOsAboutDialog {...props} />
    </Suspense>
  );
}

export function DesktopWorkspacesOverviewHost(props: OsWorkspacesOverviewProps) {
  if (!props.open) return null;
  return (
    <Suspense fallback={null}>
      <LazyOsWorkspacesOverview {...props} />
    </Suspense>
  );
}

export function DesktopAgentCreateHost(props: AgentCreateScreenProps) {
  const opened = useOpenedOnce(props.open);
  if (!opened) return null;
  return (
    <Suspense fallback={null}>
      <LazyAgentCreateScreen {...props} />
    </Suspense>
  );
}
