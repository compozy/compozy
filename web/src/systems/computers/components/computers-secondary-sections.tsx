import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Plus, Sparkles, Trash2 } from "@compozy/ui/icons";

import { Button, Checkbox, ConfirmDialog, ListingRow, StatusDot } from "@compozy/ui";

import { SettingsGroup } from "@/systems/settings/components/settings-group";

import type {
  AccountStateFixture,
  AccountUnaddedComputerFixture,
  ComputerFixture,
  LocalComputerFixture,
} from "../mocks/remote-computers-types";
import { ComputerPlatformIcon } from "./computer-platform-icon";

export interface AccountComputersSectionProps {
  account: AccountStateFixture;
  computers: readonly AccountUnaddedComputerFixture[];
  addingComputerId?: string | null;
  onAddAccountComputer: (computer: AccountUnaddedComputerFixture) => void;
  onUpgrade?: () => void;
}

function AccountComputerMeta({
  hostedOnlyBlocked,
  online,
}: {
  hostedOnlyBlocked: boolean;
  online: boolean;
}) {
  const locale = useLocale();

  return (
    <ListingRow.Meta className="mt-1">
      <span>{m.computers_not_added({}, { locale })}</span>
      <ListingRow.MetaDot />
      <span className="inline-flex items-center gap-1.5">
        <StatusDot size="sm" tone={online ? "success" : "faint"} />
        <span>
          {online ? m.computers_online({}, { locale }) : m.computers_offline({}, { locale })}
        </span>
      </span>
      {hostedOnlyBlocked ? (
        <>
          <ListingRow.MetaDot />
          <span className="text-warning">
            {m.computers_this_computer_can_only_be_reached_through_the({}, { locale })}
          </span>
        </>
      ) : null}
    </ListingRow.Meta>
  );
}

/** Block 3 of Settings → Computers (`_uiux.md` U1): account-linked computers not yet added here. */
export function AccountComputersSection({
  account,
  computers,
  addingComputerId = null,
  onAddAccountComputer,
  onUpgrade,
}: AccountComputersSectionProps) {
  const locale = useLocale();

  if (!account.signedIn || computers.length === 0) return null;

  return (
    <SettingsGroup
      data-testid="computers-on-account"
      description={m.computers_linked_to_email_from_another_device_or_command(
        { email: account.email },
        { locale }
      )}
      title={m.computers_on_your_account({}, { locale })}
    >
      {computers.map(computer => {
        const hostedOnlyBlocked = account.plan === "free" && computer.hostedOnly;
        const isAdding = addingComputerId === computer.id;
        return (
          <ListingRow
            className="min-h-14 py-3"
            data-account-computer-id={computer.id}
            interactive={false}
            key={computer.id}
          >
            <ListingRow.Icon>
              <ComputerPlatformIcon
                iconKind={computer.iconKind}
                platform={computer.platform}
                size="sm"
                tone="muted"
              />
            </ListingRow.Icon>
            <ListingRow.Main>
              <ListingRow.Name>
                <ListingRow.Title>{computer.name}</ListingRow.Title>
              </ListingRow.Name>
              <AccountComputerMeta hostedOnlyBlocked={hostedOnlyBlocked} online={computer.online} />
            </ListingRow.Main>
            <ListingRow.Trail>
              {hostedOnlyBlocked && onUpgrade ? (
                <Button onClick={onUpgrade} size="sm" type="button" variant="secondary">
                  <Sparkles aria-hidden="true" />
                  {m.computers_upgrade({}, { locale })}
                </Button>
              ) : (
                <Button
                  disabled={isAdding || hostedOnlyBlocked}
                  onClick={() => onAddAccountComputer(computer)}
                  size="sm"
                  type="button"
                  variant="secondary"
                >
                  <Plus aria-hidden="true" />
                  {isAdding ? m.computers_adding({}, { locale }) : m.computers_add({}, { locale })}
                </Button>
              )}
            </ListingRow.Trail>
          </ListingRow>
        );
      })}
    </SettingsGroup>
  );
}

export interface RemoveComputerDialogProps {
  computer: ComputerFixture | null;
  isFreePlan: boolean;
  isPending?: boolean;
  onClose: () => void;
  onConfirm: (computer: ComputerFixture, options: { unlink: boolean; uninstall: boolean }) => void;
}

export function RemoveComputerDialog({
  computer,
  isFreePlan,
  isPending = false,
  onClose,
  onConfirm,
}: RemoveComputerDialogProps) {
  const locale = useLocale();

  const [draft, setDraft] = useState<{ id: string; unlink: boolean; uninstall: boolean } | null>(
    null
  );

  if (!computer) return null;

  const unlink = draft && draft.id === computer.id ? draft.unlink : isFreePlan;
  const uninstall = draft && draft.id === computer.id ? draft.uninstall : false;

  return (
    <ConfirmDialog
      body={
        <div className="flex flex-col gap-3">
          <label
            className="flex cursor-pointer items-start gap-2.5"
            htmlFor="remove-computer-unlink"
          >
            <Checkbox
              checked={unlink}
              className="mt-0.5"
              id="remove-computer-unlink"
              onCheckedChange={next =>
                setDraft({ id: computer.id, unlink: Boolean(next), uninstall })
              }
            />
            <span className="flex flex-col gap-0.5">
              <span className="text-small-body font-medium text-fg">
                {m.computers_also_unlink_from_my_account({}, { locale })}
              </span>
              <span className="text-meta text-muted-foreground">
                {isFreePlan
                  ? m.computers_frees_your_free_computer_slot_immediately({}, { locale })
                  : m.computers_removes_this_computer_from_on_your_account_and({}, { locale })}
              </span>
            </span>
          </label>

          {computer.originKind === "ssh" && computer.sshTarget ? (
            <label
              className="flex cursor-pointer items-start gap-2.5"
              htmlFor="remove-computer-uninstall"
            >
              <Checkbox
                checked={uninstall}
                className="mt-0.5"
                id="remove-computer-uninstall"
                onCheckedChange={next =>
                  setDraft({ id: computer.id, unlink, uninstall: Boolean(next) })
                }
              />
              <span className="flex flex-col gap-0.5">
                <span className="text-small-body font-medium text-fg">
                  {m.computers_also_uninstall_compozyos_from({}, { locale })}{" "}
                  <span className="font-mono text-mono-id">{computer.sshTarget}</span>
                </span>
                <span className="text-meta text-muted-foreground">
                  {m.computers_stops_the_remote_compozyos_service_and_removes_its({}, { locale })}
                </span>
              </span>
            </label>
          ) : null}
        </div>
      }
      cancelLabel={m.computers_cancel({}, { locale })}
      confirmLabel={m.computers_remove({}, { locale })}
      description={m.computers_agents_already_running_on_name_keep_running_this(
        { name: computer.name },
        { locale }
      )}
      icon={Trash2}
      isPending={isPending}
      onConfirm={() => {
        onConfirm(computer, { unlink, uninstall });
      }}
      onOpenChange={open => {
        if (!open) onClose();
      }}
      open
      title={m.computers_remove_name({ name: computer.name }, { locale })}
      tone="destructive"
    />
  );
}

export interface DisableLocalAgentsDialogProps {
  open: boolean;
  local: LocalComputerFixture;
  isPending?: boolean;
  onClose: () => void;
  onConfirm: () => void;
}

export function DisableLocalAgentsDialog({
  open,
  local,
  isPending = false,
  onClose,
  onConfirm,
}: DisableLocalAgentsDialogProps) {
  const locale = useLocale();

  if (!open) return null;
  const count = local.activeLocalSessions;
  return (
    <ConfirmDialog
      cancelLabel={m.computers_cancel({}, { locale })}
      confirmLabel={m.computers_stop_running_agents({}, { locale })}
      description={
        count > 0
          ? (count === 1 ? m.computers_running_one : m.computers_running_many)(
              { count: count.toLocaleString(locale) },
              { locale }
            )
          : m.computers_existing_local_sessions_stay_readable_new_sessions_go({}, { locale })
      }
      isPending={isPending}
      onConfirm={onConfirm}
      onOpenChange={next => {
        if (!next) onClose();
      }}
      open
      title={m.computers_stop_running_agents_on_this_computer({}, { locale })}
      tone="warning"
    />
  );
}
