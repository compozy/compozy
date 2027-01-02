/** The switch, the system permissions, and the reason when no agent can use an app. */
import { ArrowUpRight, Download, Monitor, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Pill,
  Switch,
} from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { DESKTOP_APPS_COPY, type Permission } from "./copy";

const PERMISSIONS: readonly Permission[] = [
  "accessibility",
  "screen_recording",
  "input_monitoring",
];

export type Readiness =
  | "ready"
  | "permission-missing"
  | "app-required"
  | "update-required"
  | "stopped";

export function StatusGroup({
  enabled,
  readiness,
  onEnabled,
  onOpenSettings,
}: {
  enabled: boolean;
  readiness: Readiness;
  onEnabled: (enabled: boolean) => void;
  onOpenSettings: () => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  /** Only the desktop app knows the permissions, so a closed or old one leaves them unknown. */
  const known = readiness !== "app-required" && readiness !== "update-required";
  const missing: Permission | null = readiness === "permission-missing" ? "accessibility" : null;
  return (
    <SettingsGroup>
      <SettingRow
        control={<Switch checked={enabled} onCheckedChange={onEnabled} />}
        data-testid="desktop-apps-enabled"
        description={t.enableLine}
        label={t.enable}
      />
      {enabled && known
        ? PERMISSIONS.map(permission => (
            <PermissionRow
              allowed={permission !== missing}
              key={permission}
              onOpenSettings={onOpenSettings}
              permission={permission}
            />
          ))
        : null}
    </SettingsGroup>
  );
}

function PermissionRow({
  permission,
  allowed,
  onOpenSettings,
}: {
  permission: Permission;
  allowed: boolean;
  onOpenSettings: () => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const { name, line } = t.permissions[permission];
  return (
    <SettingRow
      control={
        allowed ? (
          <PermissionPill allowed />
        ) : (
          // In a group, the button keeps its own name next to the name of the row.
          <div>
            <Button onClick={onOpenSettings} size="sm" type="button" variant="primary">
              {t.openSettings}
              <ArrowUpRight aria-hidden="true" />
            </Button>
          </div>
        )
      }
      description={allowed ? line : t.permissionMissing}
      label={
        <span className="flex flex-wrap items-center gap-2">
          {name}
          {allowed ? null : <PermissionPill allowed={false} />}
        </span>
      }
    />
  );
}

function PermissionPill({ allowed }: { allowed: boolean }) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  return (
    <Pill form="plain" tone={allowed ? "success" : "warning"}>
      <Pill.Dot />
      {allowed ? t.allowed : t.missing}
    </Pill>
  );
}

export function ReadinessAlert({
  readiness,
  onUpdate,
}: {
  readiness: Readiness;
  onUpdate: () => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  if (readiness === "app-required") {
    return (
      <Alert variant="neutral">
        <Monitor aria-hidden="true" className="size-4" />
        <AlertTitle>{t.requiredTitle}</AlertTitle>
        <AlertDescription>{t.requiredBody}</AlertDescription>
      </Alert>
    );
  }
  if (readiness === "update-required") {
    return (
      <Alert variant="neutral">
        <Download aria-hidden="true" className="size-4" />
        <AlertTitle>{t.updateTitle}</AlertTitle>
        <AlertDescription>{t.updateBody}</AlertDescription>
        <AlertActions>
          <Button onClick={onUpdate} size="xs" type="button" variant="secondary">
            {t.update}
          </Button>
        </AlertActions>
      </Alert>
    );
  }
  if (readiness === "stopped") {
    return (
      <Alert variant="warning">
        <TriangleAlert aria-hidden="true" className="size-4" />
        <AlertTitle>{t.stoppedTitle}</AlertTitle>
        <AlertDescription>{t.stoppedBody}</AlertDescription>
      </Alert>
    );
  }
  return null;
}
