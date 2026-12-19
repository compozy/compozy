import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Info, Link2, Plus, RefreshCw, Sparkles } from "@compozy/ui/icons";

import {
  Button,
  CodeBlock,
  DialogFooter,
  EntityDialogFooter,
  ListingRow,
  Pill,
  Spinner,
  StatusDot,
} from "@compozy/ui";

import type { AccountUnaddedComputerFixture } from "../mocks/remote-computers-fixtures";
import {
  LINK_WITH_COMMAND_FIXTURE,
  type AddComputerMethod,
  type AddComputerSshStage,
} from "../mocks/remote-computers-fixtures-lane-b";
import { ComputerPlatformIcon } from "./computer-platform-icon";

export interface AddComputerAccountPathProps {
  accountEmail: string;
  isFreePlan: boolean;
  unaddedComputers: readonly AccountUnaddedComputerFixture[];
  addedIds: readonly string[];
  onAdd: (computer: AccountUnaddedComputerFixture) => void;
  onUpgrade?: () => void;
}

/** "On your account" path inside `AddComputerDialog`: one-click add for linked computers. */
export function AddComputerAccountPath({
  accountEmail,
  isFreePlan,
  unaddedComputers,
  addedIds,
  onAdd,
  onUpgrade,
}: AddComputerAccountPathProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-small-body font-semibold text-fg-strong">
          {m.computers_available_on({}, { locale })}
          {accountEmail}
        </h3>
        <span className="text-meta text-muted-foreground">
          {m.computers_linked_elsewhere_not_added_on_this_device_yet({}, { locale })}
        </span>
      </div>

      <div className="overflow-hidden rounded-lg border border-line bg-card">
        {(() => {
          const addedSet = new Set(addedIds);
          return unaddedComputers.map(item => {
            const isAdded = addedSet.has(item.id);
            const hostedBlocked = isFreePlan && item.hostedOnly;
            return (
              <ListingRow
                className="min-h-14 border-b border-line-soft py-3 last:border-b-0"
                interactive={false}
                key={item.id}
              >
                <ListingRow.Icon>
                  <ComputerPlatformIcon
                    iconKind={item.iconKind}
                    platform={item.platform}
                    size="sm"
                    tone="muted"
                  />
                </ListingRow.Icon>
                <ListingRow.Main>
                  <ListingRow.Name>
                    <ListingRow.Title>{item.name}</ListingRow.Title>
                  </ListingRow.Name>
                  <ListingRow.Meta className="mt-1">
                    <span>
                      {isAdded
                        ? m.computers_added({}, { locale })
                        : m.computers_not_added({}, { locale })}
                    </span>
                    <ListingRow.MetaDot />
                    <span className="inline-flex items-center gap-1.5">
                      <StatusDot size="sm" tone={item.online ? "success" : "faint"} />
                      <span>
                        {item.online
                          ? m.computers_online({}, { locale })
                          : m.computers_offline({}, { locale })}
                      </span>
                    </span>
                    {hostedBlocked ? (
                      <>
                        <ListingRow.MetaDot />
                        <span className="text-warning">
                          {m.computers_only_reachable_through_the_hosted_route_pro({}, { locale })}
                        </span>
                      </>
                    ) : null}
                  </ListingRow.Meta>
                </ListingRow.Main>
                <ListingRow.Trail>
                  {isAdded ? (
                    <Pill size="xs" tone="success">
                      {m.computers_added({}, { locale })}
                    </Pill>
                  ) : hostedBlocked ? (
                    <Button onClick={onUpgrade} size="sm" type="button" variant="secondary">
                      <Sparkles aria-hidden="true" />
                      {m.computers_upgrade({}, { locale })}
                    </Button>
                  ) : (
                    <Button onClick={() => onAdd(item)} size="sm" type="button" variant="secondary">
                      <Plus aria-hidden="true" />
                      {m.computers_add({}, { locale })}
                    </Button>
                  )}
                </ListingRow.Trail>
              </ListingRow>
            );
          });
        })()}
      </div>
    </div>
  );
}

export interface AddComputerCommandPathProps {
  accountEmail: string;
  detected: boolean;
  detectedComputer?: AccountUnaddedComputerFixture | null;
  addedIds: readonly string[];
  onAdd: (computer: AccountUnaddedComputerFixture) => void;
}

/** "Link with a command" path inside `AddComputerDialog`: copyable command + live watcher. */
export function AddComputerCommandPath({
  accountEmail,
  detected,
  detectedComputer: detectedComputerProp,
  addedIds,
  onAdd,
}: AddComputerCommandPathProps) {
  const locale = useLocale();

  const detectedComputer = detectedComputerProp ?? LINK_WITH_COMMAND_FIXTURE.detectedComputer;
  const isAdded = addedIds.includes(detectedComputer.id);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-2">
        <h3 className="text-small-body font-semibold text-fg-strong">
          {m.computers_run_this_command_on_the_other_computer({}, { locale })}
        </h3>
        <p className="text-small-body text-muted-foreground">
          {m.computers_works_on_macos_linux_and_windows_it_signs({}, { locale })}{" "}
          <span className="font-medium text-fg">{accountEmail}</span>
          {m.computers_and_turns_on_remote_access_automatically({}, { locale })}
        </p>
        <CodeBlock
          code={LINK_WITH_COMMAND_FIXTURE.command}
          copyable
          density="compact"
          language="bash"
          showPrompt
        />
      </div>

      <div className="overflow-hidden rounded-lg border border-line bg-sunken/70">
        {detected ? (
          <ListingRow className="border-b-0 py-3" interactive={false}>
            <ListingRow.Icon>
              <ComputerPlatformIcon
                iconKind={detectedComputer.iconKind}
                platform={detectedComputer.platform}
                size="sm"
                tone="muted"
              />
            </ListingRow.Icon>
            <ListingRow.Main>
              <ListingRow.Name>
                <ListingRow.Title>{detectedComputer.name}</ListingRow.Title>
                <Pill size="xs" tone="success">
                  {m.computers_just_linked({}, { locale })}
                </Pill>
              </ListingRow.Name>
              <ListingRow.Meta className="mt-1">
                <span>
                  {isAdded
                    ? m.computers_added({}, { locale })
                    : m.computers_not_added({}, { locale })}
                </span>
                <ListingRow.MetaDot />
                <span className="inline-flex items-center gap-1.5">
                  <StatusDot size="sm" tone="success" />
                  <span>{m.computers_online({}, { locale })}</span>
                </span>
              </ListingRow.Meta>
            </ListingRow.Main>
            <ListingRow.Trail>
              {isAdded ? (
                <Pill size="xs" tone="success">
                  {m.computers_added({}, { locale })}
                </Pill>
              ) : (
                <Button onClick={() => onAdd(detectedComputer)} size="sm" type="button">
                  <Plus aria-hidden="true" />
                  {m.computers_add({}, { locale })}
                </Button>
              )}
            </ListingRow.Trail>
          </ListingRow>
        ) : (
          <div className="flex items-center gap-2.5 px-4 py-3 text-small-body text-muted-foreground">
            <Spinner className="size-3.5 shrink-0" />
            <span>
              {m.computers_listening_for_a_new_computer_on({}, { locale })}
              {accountEmail}…
            </span>
          </div>
        )}
      </div>
    </div>
  );
}

function SingleActionFooter({
  hint,
  actionLabel,
  variant = "outline",
  onAction,
}: {
  hint?: string;
  actionLabel: string;
  variant?: "outline" | "default";
  onAction: () => void;
}) {
  return (
    <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
      {hint ? (
        <div className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden text-form-hint text-muted-foreground">
          <Info aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
          <span className="block min-w-0 flex-1 wrap-anywhere">{hint}</span>
        </div>
      ) : null}
      <Button onClick={onAction} type="button" variant={variant}>
        {actionLabel}
      </Button>
    </DialogFooter>
  );
}

export interface AddComputerFooterProps {
  method: AddComputerMethod;
  sshStage: AddComputerSshStage;
  accountEmail: string;
  hostLabel: string;
  pickerBlocked: boolean;
  commandDetected: boolean;
  linkedCommitReached: boolean;
  onClose: () => void;
  onRequestCancel: () => void;
  onStartSsh: () => void;
  onRetry: () => void;
  onUpgrade?: () => void;
  onOpenComputer?: (name: string) => void;
  onSwitchToCommand: () => void;
  onRemoveLinked: () => void;
}

const TERMINAL_SSH_STAGES: ReadonlySet<AddComputerSshStage> = new Set([
  "plan_limit",
  "failed",
  "host_key_changed",
  "unsupported",
  "done",
]);

const PROMPT_SSH_STAGES: ReadonlySet<AddComputerSshStage> = new Set([
  "trust_host",
  "password",
  "agent_secret",
]);

function SshTerminalStageFooter({
  sshStage,
  hostLabel,
  onClose,
  onRetry,
  onUpgrade,
  onOpenComputer,
  onSwitchToCommand,
}: Pick<
  AddComputerFooterProps,
  | "sshStage"
  | "hostLabel"
  | "onClose"
  | "onRetry"
  | "onUpgrade"
  | "onOpenComputer"
  | "onSwitchToCommand"
>) {
  const locale = useLocale();

  switch (sshStage) {
    case "plan_limit":
      return onUpgrade ? (
        <EntityDialogFooter
          cancelLabel={m.computers_cancel({}, { locale })}
          hint={m.computers_unlinking_your_existing_remote_computer_also_frees_your({}, { locale })}
          onCancel={onClose}
          onPrimary={onUpgrade}
          primaryIcon={Sparkles}
          primaryLabel={m.computers_upgrade_to_pro({}, { locale })}
        />
      ) : (
        <SingleActionFooter
          actionLabel={m.computers_close({}, { locale })}
          hint={m.computers_unlinking_your_existing_remote_computer_frees_your_free({}, { locale })}
          onAction={onClose}
          variant="outline"
        />
      );
    case "failed":
      return (
        <EntityDialogFooter
          cancelLabel={m.computers_cancel({}, { locale })}
          hint={m.computers_retry_resumes_from_the_failed_step_without_repeating({}, { locale })}
          onCancel={onClose}
          onPrimary={onRetry}
          primaryIcon={RefreshCw}
          primaryLabel={m.computers_retry({}, { locale })}
        />
      );
    case "host_key_changed":
      return (
        <EntityDialogFooter
          cancelLabel={m.computers_cancel({}, { locale })}
          onCancel={onClose}
          onPrimary={onRetry}
          primaryIcon={RefreshCw}
          primaryLabel={m.computers_retry({}, { locale })}
        />
      );
    case "unsupported":
      return (
        <EntityDialogFooter
          cancelLabel={m.computers_cancel({}, { locale })}
          onCancel={onClose}
          onPrimary={onSwitchToCommand}
          primaryIcon={Link2}
          primaryLabel={m.computers_link_with_a_command({}, { locale })}
        />
      );
    case "done":
      return (
        <EntityDialogFooter
          cancelLabel={m.computers_done({}, { locale })}
          hint={m.computers_host_label_is_ready_in_your_computers_list(
            { host_label: hostLabel },
            { locale }
          )}
          onCancel={onClose}
          onPrimary={() => onOpenComputer?.(hostLabel)}
          primaryLabel={m.computers_open_host_label({ host_label: hostLabel }, { locale })}
        />
      );
    default:
      return null;
  }
}

function SshProgressStageFooter({
  sshStage,
  linkedCommitReached,
  onClose,
  onRemoveLinked,
  onRequestCancel,
}: Pick<
  AddComputerFooterProps,
  "sshStage" | "linkedCommitReached" | "onClose" | "onRemoveLinked" | "onRequestCancel"
>) {
  const locale = useLocale();

  if (linkedCommitReached) {
    return (
      <EntityDialogFooter
        cancelLabel={m.computers_close({}, { locale })}
        hint={m.computers_this_computer_is_already_linked_remove_it_instead({}, { locale })}
        onCancel={onClose}
        onPrimary={onRemoveLinked}
        primaryLabel={m.computers_remove({}, { locale })}
      />
    );
  }
  if (PROMPT_SSH_STAGES.has(sshStage)) {
    return (
      <SingleActionFooter
        actionLabel={m.computers_cancel_setup({}, { locale })}
        hint={m.computers_cancelling_stops_setup_and_frees_your_computer_slot({}, { locale })}
        onAction={onRequestCancel}
        variant="outline"
      />
    );
  }
  return (
    <EntityDialogFooter
      cancelLabel={m.computers_cancel_setup({}, { locale })}
      hint={m.computers_cancelling_stops_setup_and_frees_your_computer_slot({}, { locale })}
      isSaving={sshStage === "running"}
      onCancel={onRequestCancel}
      primaryDisabled
      primaryLabel={m.computers_adding_computer({}, { locale })}
    />
  );
}

/** Context-sensitive footer for `AddComputerDialog` reflecting setup phase & Rule 19. */
export function AddComputerFooter(props: AddComputerFooterProps) {
  const locale = useLocale();

  if (props.method === "account") {
    return (
      <SingleActionFooter
        actionLabel={m.computers_done({}, { locale })}
        hint={m.computers_linked_to_account_email_adding_connects_this_app(
          { account_email: props.accountEmail },
          { locale }
        )}
        onAction={props.onClose}
        variant="default"
      />
    );
  }
  if (props.method === "command") {
    return (
      <SingleActionFooter
        actionLabel={
          props.commandDetected
            ? m.computers_done({}, { locale })
            : m.computers_close({}, { locale })
        }
        hint={m.computers_keep_this_dialog_open_or_add_the_computer({}, { locale })}
        onAction={props.onClose}
        variant={props.commandDetected ? "default" : "outline"}
      />
    );
  }
  if (props.sshStage === "picker") {
    return (
      <EntityDialogFooter
        cancelLabel={m.computers_cancel({}, { locale })}
        hint={m.computers_checks_your_plan_and_release_signature_before_touching({}, { locale })}
        onCancel={props.onClose}
        onPrimary={props.onStartSsh}
        primaryDisabled={props.pickerBlocked}
        primaryIcon={Plus}
        primaryLabel={m.computers_add_computer({}, { locale })}
      />
    );
  }

  if (TERMINAL_SSH_STAGES.has(props.sshStage)) {
    return (
      <SshTerminalStageFooter
        hostLabel={props.hostLabel}
        onClose={props.onClose}
        onOpenComputer={props.onOpenComputer}
        onRetry={props.onRetry}
        onSwitchToCommand={props.onSwitchToCommand}
        onUpgrade={props.onUpgrade}
        sshStage={props.sshStage}
      />
    );
  }

  return (
    <SshProgressStageFooter
      linkedCommitReached={props.linkedCommitReached}
      onClose={props.onClose}
      onRemoveLinked={props.onRemoveLinked}
      onRequestCancel={props.onRequestCancel}
      sshStage={props.sshStage}
    />
  );
}
