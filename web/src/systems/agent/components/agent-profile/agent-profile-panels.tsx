import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** The focused side panels: each edits one thing with the product's own control. */
import {
  Alert,
  AlertActions,
  AlertDescription,
  Button,
  Pill,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@compozy/ui";

import { useSettingsGeneral } from "@/systems/settings";

import { useAgentSettingsPage } from "../../hooks/use-agent-settings-page";
import {
  ALWAYS_ON_DEFAULT_PERMISSION,
  permissionsBlockedMessage,
} from "../../lib/agent-permissions";
import type { AgentProfilePanel } from "../../lib/agent-profile";
import { AgentSettingsAccessSection } from "../agent-settings-access-section";
import { AgentSettingsMcpSection } from "../agent-settings-mcp-section";

const TITLES = (locale: Locale): Record<AgentProfilePanel, string> => ({
  get tools() {
    return m.agent_tools({}, { locale });
  },
});

function PanelBody({
  page,
  readOnly,
}: {
  page: ReturnType<typeof useAgentSettingsPage>;
  readOnly: boolean;
}) {
  const { agent, draft } = page;
  const settings = useSettingsGeneral();
  if (!agent || !draft) return null;
  return (
    <div className="flex flex-col gap-5">
      <AgentSettingsAccessSection
        defaultLevel={
          agent.kind === "always_on"
            ? ALWAYS_ON_DEFAULT_PERMISSION
            : settings.data?.config.permissions.mode
        }
        disabled={page.phase === "saving"}
        draft={draft}
        onPatch={page.patchDraft}
        readOnly={readOnly || page.phase === "denied"}
      />
      <AgentSettingsMcpSection
        agent={agent}
        draft={draft}
        onPatch={page.patchDraft}
        readOnly={readOnly || page.phase === "denied" || page.phase === "saving"}
        workspaceId={page.runtimeWorkspaceId}
      />
    </div>
  );
}

function PanelFoot({
  page,
  onClose,
}: {
  page: ReturnType<typeof useAgentSettingsPage>;
  onClose: () => void;
}) {
  const locale = useLocale();

  const saving = page.phase === "saving";
  return (
    <SheetFooter className="flex-row items-center justify-end gap-2">
      {page.dirty ? (
        <span className="mr-auto">
          <Pill size="sm" tone="warning">
            {m.agent_unsaved({}, { locale })}
          </Pill>
        </span>
      ) : null}
      <Button
        onClick={() => {
          page.onDiscard();
          onClose();
        }}
        size="sm"
        type="button"
        variant="ghost"
      >
        {page.dirty ? m.agent_discard({}, { locale }) : m.agent_close({}, { locale })}
      </Button>
      <Button
        aria-busy={saving}
        disabled={!page.dirty || page.saveBlocked || saving}
        onClick={page.onSave}
        size="sm"
        title={page.saveBlockedCaption}
        type="button"
      >
        {m.agent_save({}, { locale })}
      </Button>
    </SheetFooter>
  );
}

export function AgentProfilePanels({
  name,
  label,
  owner,
  panel,
  readOnly,
  onClose,
}: {
  name: string;
  label: string;
  owner?: string;
  panel: AgentProfilePanel | null;
  readOnly: boolean;
  onClose: () => void;
}) {
  const locale = useLocale();

  const page = useAgentSettingsPage({ name, section: "access" });
  return (
    <>
      <Sheet
        onOpenChange={open => {
          if (open) return;
          page.onDiscard();
          onClose();
        }}
        open={panel !== null}
      >
        <SheetContent className="flex flex-col sm:max-w-xl" data-testid="agent-profile-panel">
          <SheetHeader>
            <SheetTitle>{panel ? TITLES(locale)[panel] : ""}</SheetTitle>
            <SheetDescription>
              {readOnly
                ? m.agent_owner_looks_after_this_agent_so_this_cant(
                    { owner: owner ?? m.agent_an_extension({}, { locale }) },
                    { locale }
                  )
                : label}
            </SheetDescription>
          </SheetHeader>
          <div className="min-h-0 flex-1 overflow-y-auto px-4">
            {panel && page.permissionsBlocked ? (
              <Alert
                className="mb-4"
                data-testid="agent-profile-panel-permissions-blocked"
                variant="warning"
              >
                <AlertDescription>
                  {permissionsBlockedMessage(page.draft?.legacyPermissions, locale)}
                </AlertDescription>
                <AlertActions>
                  <Button
                    onClick={page.onOpenPermissions}
                    size="sm"
                    type="button"
                    variant="secondary"
                  >
                    {m.agent_open_permissions({}, { locale })}
                  </Button>
                </AlertActions>
              </Alert>
            ) : null}
            {panel ? <PanelBody page={page} readOnly={readOnly} /> : null}
          </div>
          {readOnly ? null : <PanelFoot onClose={onClose} page={page} />}
        </SheetContent>
      </Sheet>
      {page.unsavedGuardDialog}
    </>
  );
}
