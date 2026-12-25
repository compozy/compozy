import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import { Laptop, Link2, Terminal, UserCheck } from "@compozy/ui/icons";

import {
  cn,
  ConfirmDialog,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogHeader,
  RadioCardGroup,
  type RadioCardGroupOption,
} from "@compozy/ui";

import type { AddComputerLiveController } from "../hooks/use-live-add-computer";
import type {
  AccountUnaddedComputerFixture,
  SshHostSuggestionFixture,
} from "../lib/remote-computers-types";
import type { AddComputerMethod, AddComputerSshStage } from "../lib/computer-setup-types";
import {
  AddComputerAccountPath,
  AddComputerCommandPath,
  AddComputerFooter,
} from "./add-computer-paths";
import { AddComputerSshPicker, type SshTargetDraft } from "./add-computer-ssh-picker";
import { AddComputerSshProgressView } from "./add-computer-ssh-progress";

export interface AddComputerDialogProps {
  open: boolean;
  accountEmail: string;
  isFreePlan?: boolean;
  sshSuggestions: readonly SshHostSuggestionFixture[];
  unaddedComputers: readonly AccountUnaddedComputerFixture[];
  defaultHostPickerOpen?: boolean;
  live: AddComputerLiveController;
  setupNote?: ReactNode;
  onClose?: () => void;
  onUpgrade?: () => void;
  onOpenComputer?: (computerName: string) => void;
}

const ACTIVE_SSH_STAGES = new Set<AddComputerSshStage>([
  "running",
  "trust_host",
  "password",
  "agent_secret",
  "cancel_confirm",
]);

function resolveTarget(draft: SshTargetDraft, sshSuggestions: readonly SshHostSuggestionFixture[]) {
  const selectedSuggestion = sshSuggestions.find(
    item => item.alias === draft.host || item.hostname === draft.host
  );
  const resolvedHost = selectedSuggestion ? selectedSuggestion.hostname : draft.host;
  const resolvedUser = draft.user || selectedSuggestion?.user || "";
  const resolvedPort = draft.port && draft.port !== "22" ? `:${draft.port}` : "";
  const targetAddress = resolvedUser
    ? `${resolvedUser}@${resolvedHost}${resolvedPort}`
    : `${resolvedHost}${resolvedPort}`;
  const hostLabel = draft.name || draft.host || "computer";
  const pickerBlocked =
    !draft.host.trim() ||
    Boolean(selectedSuggestion?.alreadyAdded) ||
    Boolean(selectedSuggestion?.unsupportedPlatform);

  return { targetAddress, hostLabel, pickerBlocked };
}

function buildMethodOptions(
  unaddedCount: number,
  locale: Locale = getLocale()
): Array<RadioCardGroupOption<AddComputerMethod>> {
  const accountCountLabel =
    unaddedCount === 1
      ? m.computers_1_computer_ready_to_add({}, { locale })
      : m.computers_unadded_count_computers_ready_to_add(
          { unadded_count: unaddedCount },
          { locale }
        );
  const options: Array<RadioCardGroupOption<AddComputerMethod>> = [
    {
      value: "ssh",
      title: "SSH",
      description: m.computers_install_and_connect_over_ssh_using_your_ssh({}, { locale }),
      icon: Terminal,
    },
  ];
  if (unaddedCount > 0) {
    options.push({
      value: "account",
      title: m.computers_on_your_account({}, { locale }),
      description: accountCountLabel,
      icon: UserCheck,
    });
  }
  options.push({
    value: "command",
    title: m.computers_link_with_a_command({}, { locale }),
    description: m.computers_run_one_command_on_the_other_computer_including({}, { locale }),
    icon: Link2,
  });
  return options;
}

function buildLiveDialogView(
  live: AddComputerLiveController,
  sshSuggestions: readonly SshHostSuggestionFixture[],
  cancelConfirmOpen: boolean,
  setCancelConfirmOpen: (open: boolean) => void,
  onClose?: () => void
) {
  const target = resolveTarget(live.draft, sshSuggestions);
  const isSshProgressView = live.method === "ssh" && live.sshStage !== "picker";
  const selectMethod = (next: AddComputerMethod) => {
    live.setMethod(next);
    live.onBackToPicker();
  };
  return {
    method: live.method,
    draft: live.draft,
    sshStage: live.sshStage,
    isSshProgressView,
    resolvedLinkedCommit: live.linkedCommitReached,
    addedIds: live.addedIds,
    commandDetected: Boolean(live.detectedCommandComputer),
    targetAddress: target.targetAddress,
    hostLabel: target.hostLabel,
    pickerBlocked: target.pickerBlocked,
    cancelConfirmOpen,
    setCancelConfirmOpen,
    setDraft: live.setDraft,
    onAddAccountComputer: live.onAddAccountComputer,
    onStartSsh: live.onStartSsh,
    onRetry: live.onRetrySetup,
    onRemoveLinked: live.onRemoveLinked,
    selectMethod,
    switchToCommand: () => selectMethod("command"),
    handleRequestCancel: () => {
      if (isSshProgressView && ACTIVE_SSH_STAGES.has(live.sshStage) && !live.linkedCommitReached) {
        setCancelConfirmOpen(true);
        return;
      }
      onClose?.();
    },
    handleConfirmCancel: () => {
      setCancelConfirmOpen(false);
      live.onConfirmCancel();
    },
  };
}

/**
 * Add computer modal (`_uiux.md` U2):
 * - Three mutually exclusive paths via `RadioCardGroup` (SSH, On your account, Link with a command)
 * - Deterministic 7-step SSH progress list with inline anchored Trust / Password prompts
 * - Safe Cancel confirmation before `Linking` commits; honest `Remove` afterwards (Rule 19)
 */
export function AddComputerDialog({
  open,
  accountEmail,
  isFreePlan = false,
  sshSuggestions,
  unaddedComputers,
  defaultHostPickerOpen = false,
  live,
  setupNote,
  onClose,
  onUpgrade,
  onOpenComputer,
}: AddComputerDialogProps) {
  const locale = useLocale();

  const [cancelConfirmOpen, setCancelConfirmOpen] = useState(live.sshStage === "cancel_confirm");
  const view = buildLiveDialogView(
    live,
    sshSuggestions,
    cancelConfirmOpen,
    setCancelConfirmOpen,
    onClose
  );
  const methodOptions = buildMethodOptions(unaddedComputers.length, locale);

  return (
    <>
      <Dialog
        onOpenChange={next => {
          if (!next) view.handleRequestCancel();
        }}
        open={open}
      >
        <DialogContent
          className={cn(dialogShellClass("md"), "flex flex-col")}
          showCloseButton={false}
          unframed
        >
          <EntityDialogHeader
            description={m.computers_connect_another_machine_so_your_sessions_terminals_and(
              {},
              { locale }
            )}
            eyebrow={m.computers_computers({}, { locale })}
            icon={Laptop}
            onClose={view.handleRequestCancel}
            title={m.computers_add_computer({}, { locale })}
          />

          <EntityDialogBody className="@container/add-computer flex flex-col gap-5">
            {!view.isSshProgressView ? (
              <RadioCardGroup
                aria-label={m.computers_how_to_add_a_computer({}, { locale })}
                className={
                  methodOptions.length === 3
                    ? "@lg/add-computer:grid-cols-3"
                    : "@sm/add-computer:grid-cols-2"
                }
                iconWellSize="lg"
                onValueChange={view.selectMethod}
                options={methodOptions}
                value={view.method}
              />
            ) : null}

            {view.method === "ssh" && view.sshStage === "picker" ? (
              <AddComputerSshPicker
                defaultPickerOpen={defaultHostPickerOpen}
                onChange={view.setDraft}
                onSwitchToCommand={view.switchToCommand}
                suggestions={sshSuggestions}
                value={view.draft}
              />
            ) : null}

            {view.isSshProgressView ? (
              <AddComputerSshProgressView
                accountEmail={accountEmail}
                hostLabel={view.hostLabel}
                live={live}
                onRequestCancel={view.handleRequestCancel}
                onSwitchToCommand={view.switchToCommand}
                sshStage={view.sshStage}
                targetAddress={view.targetAddress}
              />
            ) : null}

            {view.isSshProgressView ? setupNote : null}

            {view.method === "account" ? (
              <AddComputerAccountPath
                accountEmail={accountEmail}
                addedIds={view.addedIds}
                isFreePlan={isFreePlan}
                onAdd={view.onAddAccountComputer}
                onUpgrade={onUpgrade}
                unaddedComputers={unaddedComputers}
              />
            ) : null}

            {view.method === "command" ? (
              <AddComputerCommandPath
                accountEmail={accountEmail}
                addedIds={view.addedIds}
                detectedComputer={live.detectedCommandComputer}
                onAdd={view.onAddAccountComputer}
              />
            ) : null}
          </EntityDialogBody>

          <AddComputerFooter
            accountEmail={accountEmail}
            commandDetected={view.commandDetected}
            hostLabel={view.hostLabel}
            linkedCommitReached={view.resolvedLinkedCommit}
            method={view.method}
            onClose={() => onClose?.()}
            onOpenComputer={onOpenComputer}
            onRemoveLinked={view.onRemoveLinked}
            onRequestCancel={view.handleRequestCancel}
            onRetry={view.onRetry}
            onStartSsh={view.onStartSsh}
            onSwitchToCommand={view.switchToCommand}
            onUpgrade={onUpgrade}
            pickerBlocked={view.pickerBlocked}
            sshStage={view.sshStage}
          />
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        cancelLabel={m.computers_keep_adding({}, { locale })}
        confirmLabel={m.computers_stop_setup({}, { locale })}
        description={m.computers_stops_adding_host_label_right_now_and_frees(
          { host_label: view.hostLabel, target_address: view.targetAddress },
          { locale }
        )}
        onConfirm={view.handleConfirmCancel}
        onOpenChange={view.setCancelConfirmOpen}
        open={view.cancelConfirmOpen}
        title={m.computers_stop_adding_host_label({ host_label: view.hostLabel }, { locale })}
        tone="warning"
      />
    </>
  );
}
