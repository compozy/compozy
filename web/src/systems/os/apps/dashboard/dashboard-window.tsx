import * as cases from "@compozy/i18n/messages/cases";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { ServerOff } from "@compozy/ui/icons";

import { Button, ConnectionIndicator, Empty, useTopbarSlot } from "@compozy/ui";

import { WorkspaceSetupDialogBoundary } from "../../components/desktop-shell-dialogs";
import { OsNewSessionButton } from "../../components/os-new-session-button";
import { useDesktop } from "../../hooks/use-desktop";
import { useWorkspaceSetupDefaults } from "../../hooks/use-workspace-setup-defaults";

import { useDashboardWindowModel } from "./hooks/use-dashboard-window-model";
import {
  CaseDetailPage,
  CasesPage,
  QuietPage,
  validateCaseDetailSearch,
  validateCaseListSearch,
  validateQuietSearch,
} from "@/systems/cases";
import { ActivityPage, HomeDashboard } from "@/systems/dashboard";
import { setActiveWorkspaceId } from "@/systems/workspace";

const ACTIVITY_PATH = "/activity";
const CASES_PATH = "/cases";
const QUIET_PATH = "/quiet-heartbeats";
const CASE_PATH = /^\/cases\/([^/]+)$/;

function decodeSegment(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

/**
 * Thin shell for the home window: identity, the Live pill, and the one primary
 * action live in the window head; the body is the 7-zone home dashboard. Activity,
 * its cases view and its quiet heartbeats share the window, each at its own address.
 */
export function DashboardWindow({ windowId }: { windowId: string }) {
  const route = useDesktop(state => state.windows[windowId]?.route);
  const navigate = useNavigate();
  const pathname = route?.pathname ?? "/";
  if (pathname === ACTIVITY_PATH) {
    return <ActivityPage onBack={() => void navigate({ to: "/" })} />;
  }
  if (pathname === CASES_PATH) {
    return (
      <CasesPage
        onBack={() => void navigate({ to: "/" })}
        search={validateCaseListSearch(route?.search ?? {})}
      />
    );
  }
  if (pathname === QUIET_PATH) {
    return (
      <QuietPage
        onBack={() => void navigate({ to: "/" })}
        search={validateQuietSearch(route?.search ?? {})}
      />
    );
  }
  const caseMatch = CASE_PATH.exec(pathname);
  if (caseMatch?.[1]) {
    const id = decodeSegment(caseMatch[1]);
    return (
      <CaseDetailPage
        id={id}
        key={id}
        onBack={list => void navigate({ to: "/cases", search: list })}
        search={validateCaseDetailSearch(route?.search ?? {})}
      />
    );
  }
  return <DashboardHome windowId={windowId} />;
}

function DashboardHome({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const navigate = useNavigate();
  const { connectionStatus, hasActiveWorkspace, isCreating, liveEnabled, openForAgent } =
    useDashboardWindowModel(windowId);
  /** `null` until the first request, so Home does not load the dialog data. */
  const [setupOpen, setSetupOpen] = useState<boolean | null>(null);

  useTopbarSlot({
    status: (
      // A narrow head has room for the page name and the actions only.
      <ConnectionIndicator
        className="@max-md/topbar:sr-only"
        data-testid="home-connection-indicator"
        status={connectionStatus}
      />
    ),
    actions: (
      <>
        <Button onClick={() => void navigate({ to: CASES_PATH })} size="sm" variant="secondary">
          {cases.cases_activity_cases({}, { locale })}
        </Button>
        <OsNewSessionButton
          canStart={hasActiveWorkspace}
          busy={isCreating}
          onNewSession={() => openForAgent("")}
        />
      </>
    ),
  });

  if (connectionStatus === "disconnected") {
    return (
      <div className="flex flex-1 items-center justify-center p-8" data-testid="home-error">
        <Empty
          description={m.shell_apps_start_compozy_os_on_this_computer_to_see({}, { locale })}
          icon={ServerOff}
          title={m.shell_apps_compozy_os_isnt_running({}, { locale })}
        />
      </div>
    );
  }

  return (
    <>
      <HomeDashboard
        liveEnabled={liveEnabled}
        onAddProject={() => setSetupOpen(true)}
        onOpenActivity={() => void navigate({ to: "/activity" })}
      />
      {setupOpen === null ? null : (
        <HomeProjectSetup onOpenChange={setSetupOpen} open={setupOpen} />
      )}
    </>
  );
}

/** Add project from the first run. Home then shows the new project and its tasks. */
function HomeProjectSetup({
  onOpenChange,
  open,
}: {
  onOpenChange: (open: boolean) => void;
  open: boolean;
}) {
  const defaults = useWorkspaceSetupDefaults(open);
  return (
    <WorkspaceSetupDialogBoundary
      defaults={defaults}
      onOpenChange={onOpenChange}
      onWorkspaceResolved={setActiveWorkspaceId}
      open={open}
    />
  );
}
