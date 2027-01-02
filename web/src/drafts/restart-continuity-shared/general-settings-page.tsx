/** Settings › General around the restart report, which comes right after Updates. */
import { Settings } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button } from "@compozy/ui";

import { SettingsWindowNav } from "@/systems/os/apps/settings/settings-window-nav";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { NEXT_VERSION } from "./fixtures";

export function GeneralSettingsPage({ children }: { children: ReactNode }) {
  return (
    <DraftShell
      app="dashboard"
      glyph={<Settings aria-hidden="true" />}
      title="Settings"
      topbar={{ crumb: "General" }}
    >
      <div className="@container flex min-h-0 flex-1 flex-col overflow-hidden">
        <div className="flex min-h-0 flex-1 flex-col @min-settings-takeover:flex-row">
          <SettingsWindowNav
            activeSlug="general"
            connection="connected"
            onNavigate={() => undefined}
          />
          <SettingsPageFrame slug="general" width="form">
            <div className="flex flex-col gap-8">
              <SettingsGroup
                action={
                  <Button size="sm" type="button" variant="ghost">
                    Check for updates
                  </Button>
                }
                title="Updates"
              >
                <SettingRow
                  control={
                    <span className="text-small-body text-muted-foreground">
                      {NEXT_VERSION}, up to date
                    </span>
                  }
                  label="CompozyOS"
                />
              </SettingsGroup>
              {children}
            </div>
          </SettingsPageFrame>
        </div>
      </div>
    </DraftShell>
  );
}
