import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { AlertCircle, ServerIcon, Terminal } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
  Disclosure,
  Field,
  FieldDescription,
  FieldLabel,
  FormSection,
  Input,
  Pill,
} from "@compozy/ui";

import { inlineMessage } from "@/lib/inline-message";

import type { SshHostSuggestionFixture } from "../mocks/remote-computers-fixtures";

export interface SshTargetDraft {
  host: string;
  user: string;
  port: string;
  name: string;
}

export interface AddComputerSshPickerProps {
  suggestions: readonly SshHostSuggestionFixture[];
  value: SshTargetDraft;
  onChange: (next: SshTargetDraft) => void;
  /** Default combobox open state for prototype review. */
  defaultPickerOpen?: boolean;
  /** Optional inline link to jump to "Link with a command" when platform is unsupported. */
  onSwitchToCommand?: () => void;
}

function parseSshTarget(raw: string, value: SshTargetDraft): SshTargetDraft | null {
  const clean = raw.trim();
  if (!clean) return null;
  const atIndex = clean.indexOf("@");
  const parsedUser = atIndex > 0 ? clean.slice(0, atIndex) : value.user;
  const hostPart = atIndex > 0 ? clean.slice(atIndex + 1) : clean;
  const colonIndex = hostPart.lastIndexOf(":");
  const parsedHost = colonIndex > 0 ? hostPart.slice(0, colonIndex) : hostPart;
  const parsedPort = colonIndex > 0 ? hostPart.slice(colonIndex + 1) : value.port || "22";

  return {
    host: parsedHost,
    user: parsedUser,
    port: parsedPort,
    name: parsedHost.split(".")[0] || parsedHost,
  };
}

function sshHostLabel(value: SshTargetDraft, matched?: SshHostSuggestionFixture) {
  return value.host
    ? matched
      ? `${matched.alias} (${matched.user}@${matched.hostname})`
      : value.user
        ? `${value.user}@${value.host}${value.port && value.port !== "22" ? `:${value.port}` : ""}`
        : value.host
    : undefined;
}

/**
 * SSH host selector fed by `~/.ssh/config` and `~/.ssh/known_hosts`, with
 * free-entry support and compact inline disclosure for User, Port, and Name.
 */
export function AddComputerSshPicker({
  suggestions,
  value,
  onChange,
  defaultPickerOpen = false,
  onSwitchToCommand,
}: AddComputerSshPickerProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(defaultPickerOpen);
  const [search, setSearch] = useState("");

  const configHosts = suggestions.filter(item => item.source === "ssh_config");
  const knownHosts = suggestions.filter(item => item.source === "known_hosts");
  const matched = suggestions.find(
    item => item.alias === value.host || item.hostname === value.host
  );

  const trimmedSearch = search.trim();
  const searchMatchesExisting = suggestions.some(
    item =>
      item.alias.toLowerCase() === trimmedSearch.toLowerCase() ||
      item.hostname.toLowerCase() === trimmedSearch.toLowerCase()
  );

  const selectSuggestion = (suggestion: SshHostSuggestionFixture) => {
    onChange({
      host: suggestion.alias,
      user: suggestion.user,
      port: String(suggestion.port),
      name: suggestion.alias,
    });
    setOpen(false);
    setSearch("");
  };

  const selectCustomHost = (raw: string) => {
    const target = parseSshTarget(raw, value);
    if (!target) return;
    onChange(target);
    setOpen(false);
    setSearch("");
  };

  const triggerLabel = sshHostLabel(value, matched);

  return (
    <FormSection
      description={m.computers_suggestions_come_from_your_local_ssh_config_and({}, { locale })}
      icon={Terminal}
      title={m.computers_ssh_host({}, { locale })}
    >
      <Field>
        <FieldLabel htmlFor="add-computer-ssh-host">{m.computers_host({}, { locale })}</FieldLabel>
        <CommandSelect onOpenChange={setOpen} open={open}>
          <CommandSelectTrigger
            fieldLabel={m.computers_host({}, { locale })}
            icon={<ServerIcon aria-hidden="true" className="size-3.5" />}
            id="add-computer-ssh-host"
            label={triggerLabel}
            placeholder={m.computers_pick_an_ssh_alias_or_enter_user_host({}, { locale })}
            selected={Boolean(value.host)}
          />
          <CommandSelectShell
            inputPlaceholder={m.computers_search_ssh_config_or_type_user_host({}, { locale })}
            inputProps={{
              onValueChange: setSearch,
              value: search,
            }}
          >
            <CommandList>
              <CommandEmpty>{m.computers_no_matching_ssh_hosts({}, { locale })}</CommandEmpty>
              {configHosts.length > 0 ? (
                <CommandSelectGroup heading={m.computers_from_ssh_config({}, { locale })}>
                  {configHosts.map(item => (
                    <CommandItem
                      data-checked={value.host === item.alias ? "true" : undefined}
                      key={item.alias}
                      onSelect={() => selectSuggestion(item)}
                      value={`${item.alias} ${item.user}@${item.hostname}`}
                    >
                      <ServerIcon aria-hidden="true" className="size-3.5 text-subtle" />
                      <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 gap-y-0.5 whitespace-normal wrap-anywhere">
                        <span className="min-w-0 font-medium text-fg">{item.alias}</span>
                        <span className="min-w-0 font-mono text-mono-id text-muted-foreground">
                          {item.user}@{item.hostname}
                          {item.port !== 22 ? `:${item.port}` : ""}
                        </span>
                      </div>
                      {item.alreadyAdded ? (
                        <Pill size="xs" tone="neutral">
                          {m.computers_already_added({}, { locale })}
                        </Pill>
                      ) : null}
                    </CommandItem>
                  ))}
                </CommandSelectGroup>
              ) : null}

              {knownHosts.length > 0 ? (
                <CommandSelectGroup heading={m.computers_recent_known_hosts({}, { locale })}>
                  {knownHosts.map(item => (
                    <CommandItem
                      data-checked={value.host === item.alias ? "true" : undefined}
                      key={item.alias}
                      onSelect={() => selectSuggestion(item)}
                      value={`${item.alias} ${item.user}@${item.hostname}`}
                    >
                      <ServerIcon aria-hidden="true" className="size-3.5 text-subtle" />
                      <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 gap-y-0.5 whitespace-normal wrap-anywhere">
                        <span className="min-w-0 font-medium text-fg">{item.alias}</span>
                        <span className="min-w-0 font-mono text-mono-id text-muted-foreground">
                          {item.user}@{item.hostname}
                        </span>
                      </div>
                    </CommandItem>
                  ))}
                </CommandSelectGroup>
              ) : null}

              {trimmedSearch && !searchMatchesExisting ? (
                <CommandSelectGroup heading={m.computers_manual_host({}, { locale })}>
                  <CommandItem
                    onSelect={() => selectCustomHost(trimmedSearch)}
                    value={trimmedSearch}
                  >
                    <Terminal aria-hidden="true" className="size-3.5 text-subtle" />
                    <span className="min-w-0 whitespace-normal wrap-anywhere">
                      {m.computers_connect_to({}, { locale })}{" "}
                      <span className="font-mono text-mono-id font-medium text-fg">
                        {trimmedSearch}
                      </span>
                    </span>
                  </CommandItem>
                </CommandSelectGroup>
              ) : null}
            </CommandList>
          </CommandSelectShell>
        </CommandSelect>
        <FieldDescription>
          {m.computers_compozyos_installs_the_verified_release_over_ssh_and({}, { locale })}
        </FieldDescription>
      </Field>

      {matched?.alreadyAdded ? (
        <Alert variant="warning">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>
            {matched.alias}
            {m.computers_is_already_in_your_computers({}, { locale })}
          </AlertTitle>
          <AlertDescription>
            {m.computers_choose_another_host_or_open({}, { locale })}
            {matched.alias}
            {m.computers_from_your_computers_list({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      {matched?.unsupportedPlatform ? (
        <Alert variant="warning">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{m.computers_not_supported_over_ssh({}, { locale })}</AlertTitle>
          <AlertDescription className="flex flex-col gap-1.5">
            <span>
              {inlineMessage(
                command => m.computers_system_not_supported_over_ssh({ command }, { locale }),
                <span className="font-mono text-mono-id text-fg">compozy remote link</span>
              )}
            </span>
            {onSwitchToCommand ? (
              <button
                className="w-fit cursor-pointer font-medium text-fg underline underline-offset-3 focus-visible:shadow-focus-ring focus-visible:outline-none"
                onClick={onSwitchToCommand}
                type="button"
              >
                {m.computers_switch_to_link_with_a_command({}, { locale })}
              </button>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}

      <Disclosure label={m.computers_user_port_and_display_name({}, { locale })} variant="inline">
        <div className="grid grid-cols-1 gap-3 @md/add-computer:grid-cols-[minmax(0,1fr)_6rem_minmax(0,1fr)]">
          <Field>
            <FieldLabel htmlFor="add-computer-ssh-user">
              {m.computers_user({}, { locale })}
            </FieldLabel>
            <Input
              id="add-computer-ssh-user"
              onChange={event => onChange({ ...value, user: event.target.value })}
              placeholder={m.computers_default_from_ssh_config({}, { locale })}
              value={value.user}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="add-computer-ssh-port">
              {m.computers_port({}, { locale })}
            </FieldLabel>
            <Input
              id="add-computer-ssh-port"
              inputMode="numeric"
              onChange={event => onChange({ ...value, port: event.target.value })}
              placeholder="22"
              value={value.port}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="add-computer-ssh-name">
              {m.computers_display_name({}, { locale })}
            </FieldLabel>
            <Input
              id="add-computer-ssh-name"
              onChange={event => onChange({ ...value, name: event.target.value })}
              placeholder={value.host || "devbox"}
              value={value.name}
            />
          </Field>
        </div>
      </Disclosure>
    </FormSection>
  );
}
