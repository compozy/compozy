import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useState } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { deferComponent } from "@/lib/defer-component";
import { USER_SCOPE_SELECTOR, useActiveWorkspace } from "@/systems/workspace";

import { getAllProjects, useArchivedCleanup } from "../../hooks/use-archived-cleanup";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { CleanupScope } from "../../lib/archived-cleanup-model";
import { ArchivedCleanupFooter } from "./archived-cleanup-footer";

// The dialog brings the date picker and its calendar locales, which no other part of the list uses.
const DeferredArchivedCleanupDialog = deferComponent(() =>
  import("./archived-cleanup-dialog").then(module => module.ArchivedCleanupDialog)
);

const getUserScopeName = m.session_sidebar_user;

/**
 * The Archived list's "Clean up history" (#1717): the footer verb and its dialog, bound to the
 * daemon. Only the archive shelf shows them, but the run is watched on every shelf, so a cleanup
 * that ends while the list shows Active or Later still announces its end. It needs one profile and
 * a settled scope: under All profiles there is nothing to show.
 */
export function ArchivedCleanup({
  view,
  testIdPrefix,
}: {
  view: Pick<
    SessionListViewModel,
    | "computerId"
    | "shelf"
    | "archivedCount"
    | "allProjects"
    | "focusedWorkspaceId"
    | "focusedScopeName"
    | "scopeLabel"
  >;
  testIdPrefix: string;
}) {
  const locale = useLocale();

  if (isRemoteComputerId(view.computerId)) return null;
  const profile = view.scopeLabel;
  const scope: CleanupScope | null = view.allProjects
    ? { allWorkspaces: true }
    : view.focusedWorkspaceId
      ? { workspaceId: view.focusedWorkspaceId }
      : null;
  if (!profile || !scope) return null;
  return (
    <ConnectedArchivedCleanup
      archivedCount={view.archivedCount}
      profile={profile}
      scope={scope}
      scopeName={view.allProjects ? getAllProjects({}, { locale }) : view.focusedScopeName}
      testIdPrefix={testIdPrefix}
      visible={view.shelf === "archive"}
    />
  );
}

function ConnectedArchivedCleanup({
  profile,
  scope,
  scopeName,
  archivedCount,
  testIdPrefix,
  visible,
}: {
  profile: string;
  scope: CleanupScope;
  scopeName: string;
  archivedCount?: number;
  testIdPrefix: string;
  /** The archive shelf is showing; elsewhere only the run's end is announced. */
  visible: boolean;
}) {
  const locale = useLocale();

  const { registeredWorkspaces } = useActiveWorkspace();
  const names = new Map(registeredWorkspaces.map(workspace => [workspace.id, workspace.name]));
  const cleanup = useArchivedCleanup({
    profile,
    scope,
    projectName: id =>
      id === "" || id === USER_SCOPE_SELECTOR
        ? getUserScopeName({}, { locale })
        : (names.get(id) ?? id),
  });
  // Load the dialog on the first open, then keep it mounted so that it can animate its close.
  const [requested, setRequested] = useState(cleanup.open);
  if (cleanup.open && !requested) setRequested(true);
  if (!visible) return null;
  return (
    <>
      <ArchivedCleanupFooter
        archivedCount={archivedCount}
        onCleanUp={() => cleanup.setOpen(true)}
        onPreload={DeferredArchivedCleanupDialog.load}
        progress={cleanup.progress}
        testIdPrefix={`${testIdPrefix}-archived-cleanup`}
      />
      {requested ? (
        <DeferredArchivedCleanupDialog
          acrossProjects={"allWorkspaces" in scope}
          counting={cleanup.counting}
          counts={cleanup.counts}
          impact={cleanup.impact}
          onConfirm={cleanup.confirm}
          onOpenChange={cleanup.setOpen}
          onOptionsChange={cleanup.setOptions}
          onRetry={cleanup.retry}
          onStop={cleanup.stop}
          open={cleanup.open}
          options={cleanup.options}
          phase={cleanup.phase}
          previewError={cleanup.previewError}
          scopeName={scopeName}
          starting={cleanup.starting}
        />
      ) : null}
    </>
  );
}
