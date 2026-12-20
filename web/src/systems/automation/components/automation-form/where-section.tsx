import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, Field, FieldDescription, FieldLabel } from "@compozy/ui";
import { WifiOff } from "@compozy/ui/icons";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useOptionalUpgradeSheetActions } from "@/systems/account";
import { findComputerById, RunOnPicker, useComputers } from "@/systems/computers";

import { AutomationFormSection } from "./automation-form-section";

interface WhereSectionProps {
  computerId: ComputerId | undefined;
  mode: "create" | "edit";
  number: number;
  onComputerChange: (next: ComputerId) => void;
  timeZone?: string;
}

/**
 * Scheduled-job ownership selector (`_uiux.md` U4, UT-094).
 *
 * Jobs belong to one concrete computer and run there even when the controller
 * is closed — `Auto` is intentionally omitted (`allowAuto={false}`). Hidden when
 * only this computer exists.
 */
export function WhereSection({
  computerId,
  mode,
  number,
  onComputerChange,
  timeZone,
}: WhereSectionProps) {
  const locale = useLocale();

  const computers = useComputers();
  const upgradeSheet = useOptionalUpgradeSheetActions();
  const effectiveComputerId = normalizeComputerId(computerId);

  const hasRemote = computers.computerViews.some(computer => computer.enabled);
  const show = hasRemote || !computers.localView.localRunAgents;

  if (!show) return null;

  const selectedRemote = findComputerById(computers.computers, effectiveComputerId);
  const isOffline = selectedRemote?.status === "offline";
  const ownerName = isRemoteComputerId(effectiveComputerId)
    ? (selectedRemote?.name ?? effectiveComputerId)
    : m.automation_this_computer_2({}, { locale });

  return (
    <AutomationFormSection
      data-testid="automation-form-where"
      description={m.automation_choose_which_computer_stores_and_schedules_this_job({}, { locale })}
      number={number}
      title={m.automation_where_it_runs({}, { locale })}
    >
      <Field>
        <FieldLabel htmlFor="automation-run-on">{m.automation_run_on({}, { locale })}</FieldLabel>
        <RunOnPicker
          allowAuto={false}
          computers={computers.computerViews}
          hideWhenSingleComputer
          loadBalancingEnabled={false}
          localComputer={computers.localView}
          locked={mode === "edit"}
          onChange={next => {
            if (next !== "auto") onComputerChange(next);
          }}
          onUpgrade={upgradeSheet ? () => upgradeSheet.openUpgradeSheet() : undefined}
          testId="automation-run-on-picker"
          triggerId="automation-run-on"
          value={effectiveComputerId}
        />
        <FieldDescription data-testid="automation-where-hint">
          {m.automation_this_job_is_saved_on({}, { locale })} {ownerName}{" "}
          {m.automation_and_runs_there_even_when_this_app_is({}, { locale })}
          {timeZone ? m.automation_schedule_runs_in_timezone({ timeZone }, { locale }) : ""}
        </FieldDescription>
        {isOffline && selectedRemote ? (
          <Alert data-testid="automation-offline-notice" variant="warning">
            <WifiOff aria-hidden="true" className="size-4" />
            <AlertDescription>
              {selectedRemote.name}{" "}
              {m.automation_is_offline_reconnect_or_pick_another_computer_before({}, { locale })}
            </AlertDescription>
          </Alert>
        ) : null}
      </Field>
    </AutomationFormSection>
  );
}
