import { useNavigate } from "@tanstack/react-router";

import { normalizeComputerId } from "@/lib/computer-scope";
import { SessionLabelSettings } from "@/systems/session";
import { useSettingsTopbar } from "@/systems/settings";
import type { SettingsSectionPageProps } from "@/systems/os/apps/settings/settings-window";

/** Settings → Labels (`/settings/labels`). */
export function LabelsSettingsPage({ labelOwner }: SettingsSectionPageProps) {
  const navigate = useNavigate();
  useSettingsTopbar();

  return (
    <SessionLabelSettings
      initialComputerId={labelOwner?.computerId}
      initialProfile={labelOwner?.profile}
      onOpenSession={(sessionId, owner) => {
        const computer = normalizeComputerId(owner.computerId);
        void navigate({
          to: "/sessions/$sessionId",
          params: { sessionId },
          search: computer !== "local" ? { computer } : undefined,
        });
      }}
    />
  );
}
