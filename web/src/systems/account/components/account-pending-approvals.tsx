import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, Check, Clock, ShieldCheck, X } from "@compozy/ui/icons";

import { Button, Disclosure, ListingRow, Pill, Spinner, StatusDot } from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { KeyFingerprint } from "@/systems/computers/components/key-fingerprint";
import type {
  ApprovalState,
  PendingApprovalFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

export interface AccountPendingApprovalsSectionProps {
  approvals: readonly PendingApprovalFixture[];
  onApprove: (approvalId: string) => void;
  onDeny: (approvalId: string) => void;
}

const ACTIVE_RANK: Record<Extract<ApprovalState, "pending" | "delivering">, number> = {
  pending: 0,
  delivering: 1,
};

function DecidedStatusPill({ state }: { state: PendingApprovalFixture["state"] }) {
  const locale = useLocale();

  if (state === "approved") {
    return (
      <Pill size="xs" tone="success">
        {m.account_approved({}, { locale })}
      </Pill>
    );
  }
  if (state === "denied") {
    return (
      <Pill size="xs" tone="destructive">
        {m.account_denied({}, { locale })}
      </Pill>
    );
  }
  return (
    <Pill size="xs" tone="neutral">
      {m.account_expired({}, { locale })}
    </Pill>
  );
}

/**
 * Pending and recent device approvals (`_uiux.md` U3, US-021 AC-3):
 * - Floats above Account → Devices so time-sensitive requests stay visible
 * - Matches Screen 02 treatment: inline fingerprint on the secondary line, no nested boxes
 * - Amber indicator only on actionable pending rows; decided/expired items collapse into a disclosure
 */
export function AccountPendingApprovalsSection({
  approvals,
  onApprove,
  onDeny,
}: AccountPendingApprovalsSectionProps) {
  const locale = useLocale();

  if (approvals.length === 0) return null;

  const active = approvals
    .filter(
      (item): item is PendingApprovalFixture & { state: "pending" | "delivering" } =>
        item.state === "pending" || item.state === "delivering"
    )
    .sort((a, b) => {
      const rankDiff = ACTIVE_RANK[a.state] - ACTIVE_RANK[b.state];
      if (rankDiff !== 0) return rankDiff;
      if (a.state === "pending" && b.state === "pending" && a.canDecide !== b.canDecide) {
        return a.canDecide ? -1 : 1;
      }
      return 0;
    });

  const recent = approvals.filter(
    item => item.state === "approved" || item.state === "denied" || item.state === "expired"
  );

  const pendingCount = active.filter(item => item.state === "pending").length;

  return (
    <SettingsGroup
      action={
        pendingCount > 0 ? (
          <Pill size="xs" tone="warning">
            {pendingCount}
            {m.account_waiting({}, { locale })}
          </Pill>
        ) : undefined
      }
      data-testid="account-pending-approvals"
      description={
        pendingCount > 0
          ? m.account_compare_on_the_requesting_device_before_approving({}, { locale })
          : m.account_decisions_from_the_last_24_hours({}, { locale })
      }
      help={m.account_when_a_computer_requires_approval_for_new_devices({}, { locale })}
      title={m.account_pending_approvals({}, { locale })}
    >
      {active.map(approval => {
        const isPending = approval.state === "pending";
        const isActionable = isPending && approval.canDecide;

        return (
          <ListingRow
            className="min-h-14 py-3 wrap-anywhere"
            data-approval-id={approval.id}
            data-approval-state={approval.state}
            interactive={false}
            key={approval.id}
          >
            <ListingRow.Icon>
              <ComputerPlatformIcon
                deviceKind={approval.deviceKind}
                size="sm"
                tone={isActionable ? "default" : "muted"}
              />
            </ListingRow.Icon>

            <ListingRow.Main className="@max-lg/listing-row:col-span-2">
              <ListingRow.Name className="flex-wrap gap-y-1">
                {isActionable ? <StatusDot size="sm" tone="warning" /> : null}
                <ListingRow.Title className="wrap-anywhere whitespace-normal">
                  {approval.deviceName}
                </ListingRow.Title>
                <span className="inline-flex min-w-0 items-center gap-1 text-meta text-muted-foreground">
                  <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
                  <span className="font-medium text-fg">{approval.computerName}</span>
                </span>
                {approval.state === "delivering" ? (
                  <Pill
                    className="h-auto max-w-full leading-normal whitespace-normal"
                    form="plain"
                    size="xs"
                    tone="neutral"
                  >
                    <Spinner aria-hidden="true" className="size-3 shrink-0" />
                    <span>
                      {m.account_delivering_to({}, { locale })}
                      {approval.computerName}…
                    </span>
                  </Pill>
                ) : null}
              </ListingRow.Name>

              <ListingRow.Meta>
                <KeyFingerprint layout="inline" value={approval.keyFingerprint} />
                <ListingRow.MetaDot />
                <span className="inline-flex items-center gap-1">
                  <Clock aria-hidden="true" className="size-3 shrink-0 text-faint" />
                  <span>{approval.createdLabel}</span>
                </span>
              </ListingRow.Meta>

              {isPending && !approval.canDecide ? (
                <p className="text-meta text-muted-foreground">
                  {m.account_approve_on({}, { locale })}
                  {approval.computerName}
                  {m.account_or_from_a_device_it_already_trusts({}, { locale })}
                </p>
              ) : null}

              {approval.state === "delivering" ? (
                <p className="text-meta text-muted-foreground">
                  {m.account_signed_decision_sent_waiting_for({}, { locale })}
                  {approval.computerName}
                  {m.account_confirmation_end({}, { locale })}
                </p>
              ) : null}
            </ListingRow.Main>

            {isPending ? (
              <ListingRow.Trail className="min-w-0 flex-wrap justify-end gap-1.5 @max-lg/listing-row:col-span-full">
                <Button
                  disabled={!approval.canDecide}
                  onClick={() => onDeny(approval.id)}
                  size="sm"
                  title={
                    approval.canDecide
                      ? m.account_deny_device_name({ device_name: approval.deviceName }, { locale })
                      : m.account_approve_on_computer_name_or_from_a_device(
                          { computer_name: approval.computerName },
                          { locale }
                        )
                  }
                  type="button"
                  variant="outline"
                >
                  <X aria-hidden="true" />
                  {m.account_deny({}, { locale })}
                </Button>
                <Button
                  disabled={!approval.canDecide}
                  onClick={() => onApprove(approval.id)}
                  size="sm"
                  title={
                    approval.canDecide
                      ? m.account_approve_device_name(
                          { device_name: approval.deviceName },
                          { locale }
                        )
                      : m.account_approve_on_computer_name_or_from_a_device(
                          { computer_name: approval.computerName },
                          { locale }
                        )
                  }
                  type="button"
                  variant="default"
                >
                  <Check aria-hidden="true" />
                  {m.account_approve({}, { locale })}
                </Button>
              </ListingRow.Trail>
            ) : null}
          </ListingRow>
        );
      })}

      {recent.length > 0 ? (
        <div className="border-t border-line-soft px-4 py-2.5 first:border-t-0">
          <Disclosure
            defaultOpen={false}
            label={
              <span className="text-small-body font-medium text-muted-foreground">
                {m.account_recent_decisions({}, { locale })}
                {recent.length})
              </span>
            }
            size="sm"
            variant="inline"
          >
            <div className="mt-1 flex flex-col divide-y divide-line-soft">
              {recent.map(item => (
                <div
                  className="flex flex-wrap items-center justify-between gap-3 py-2.5 first:pt-1 last:pb-0"
                  data-approval-id={item.id}
                  data-approval-state={item.state}
                  key={item.id}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <ComputerPlatformIcon deviceKind={item.deviceKind} size="xs" tone="muted" />
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-1.5 wrap-anywhere">
                        <span className="wrap-anywhere text-small-body font-medium text-fg">
                          {item.deviceName}
                        </span>
                        <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
                        <span className="text-small-body text-muted-foreground">
                          {item.computerName}
                        </span>
                        <DecidedStatusPill state={item.state} />
                      </div>
                      <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-form-hint wrap-anywhere text-subtle">
                        <KeyFingerprint
                          copyable={false}
                          layout="inline"
                          value={item.keyFingerprint}
                        />
                        <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
                        <span>{item.createdLabel}</span>
                        {item.state === "approved" ? (
                          <>
                            <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
                            <span className="inline-flex items-center gap-1">
                              <ShieldCheck aria-hidden="true" className="size-3 text-success" />
                              <span>
                                {m.account_applied_on({}, { locale })}
                                {item.computerName}
                              </span>
                            </span>
                          </>
                        ) : null}
                        {item.state === "expired" ? (
                          <>
                            <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
                            <span>{m.account_no_decision_within_10_minutes({}, { locale })}</span>
                          </>
                        ) : null}
                      </div>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </Disclosure>
        </div>
      ) : null}
    </SettingsGroup>
  );
}
