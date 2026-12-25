import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert, KeyRound, RotateCw, Settings2, Terminal } from "@compozy/ui/icons";
import type { ComponentType, ReactNode } from "react";

import { Button, Disclosure, PopoverPanel, Spinner } from "@compozy/ui";

import { MCPCommandBlock } from "./mcp-panel-parts";

export interface MCPIssuePanelProps {
  server: string;
  /** One line on what went wrong, e.g. "It started but offered no tools". */
  summary?: string;
  /** What the server itself said, verbatim. */
  reason?: string | null;
  /** The daemon classifies the failure before it redacts the diagnostic. */
  failureClass?: string;
  /**
   * Whether the server is a command on this computer (stdio); a remote server gets no advice
   * about its command. Defaults to `true` for callers that do not know the transport.
   */
  local?: boolean;
  /** A check of the server is running. */
  checking?: boolean;
  /** The last check answered and the server still is not working. */
  stillFailing?: boolean;
  /** Asks CompozyOS to try the server again. */
  onCheck: () => void;
  /** Opens the server in Settings; absent when the panel already lives there. */
  onOpenSettings?: () => void;
  onClose: () => void;
}

function Suggestion({
  icon: Icon,
  children,
}: {
  icon: ComponentType<{ className?: string; "aria-hidden"?: true }>;
  children: ReactNode;
}) {
  return (
    <li className="flex items-start gap-2.5 text-small-body text-fg">
      <Icon aria-hidden={true} className="mt-0.5 size-3.5 shrink-0 text-faint" />
      <span>{children}</span>
    </li>
  );
}

function issueSuggestion(
  failureClass: string | undefined,
  local: boolean,
  locale: Locale = getLocale()
) {
  switch (failureClass) {
    case "auth":
      return (
        <Suggestion icon={KeyRound}>
          {m.settings_mcp_check_that_its_key_is_set_and_still({}, { locale })}
        </Suggestion>
      );
    case "response_too_large":
      return (
        <Suggestion icon={Settings2}>
          {m.settings_mcp_reduce_the_number_of_tools_the_server_returns({}, { locale })}
        </Suggestion>
      );
    case "schema":
      return (
        <Suggestion icon={Settings2}>
          {m.settings_mcp_check_the_tool_schemas_on_the_server({}, { locale })}
        </Suggestion>
      );
    case "timeout":
      return (
        <Suggestion icon={RotateCw}>
          {m.settings_mcp_check_that_the_server_responds_in_time({}, { locale })}
        </Suggestion>
      );
    case "transport":
      return (
        <Suggestion icon={Settings2}>
          {m.settings_mcp_check_the_server_address_and_network_connection({}, { locale })}
        </Suggestion>
      );
    case "command":
    case undefined:
      return local ? (
        <Suggestion icon={Terminal}>
          {m.settings_mcp_make_sure_its_command_runs_on_this_computer({}, { locale })}
        </Suggestion>
      ) : null;
    default:
      return null;
  }
}

/** Why a server is not working, what to check, and Check again. */
export function MCPIssuePanel({
  server,
  summary,
  reason,
  failureClass,
  local = true,
  checking = false,
  stillFailing = false,
  onCheck,
  onOpenSettings,
  onClose,
}: MCPIssuePanelProps) {
  const locale = useLocale();

  const suggestion = issueSuggestion(failureClass, local, locale);
  return (
    <PopoverPanel
      data-testid="mcp-issue-panel"
      icon={CircleAlert}
      tone="destructive"
      title={m.settings_mcp_server_isnt_working({ server }, { locale })}
      subtitle={summary}
      onClose={onClose}
      footer={
        <>
          {onOpenSettings ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="-ms-1.5 text-muted-foreground"
              onClick={onOpenSettings}
            >
              <Settings2 data-icon="inline-start" />
              {m.settings_mcp_open_in_settings({}, { locale })}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            className="ms-auto"
            disabled={checking}
            onClick={onCheck}
            data-testid="mcp-issue-panel-check"
          >
            {checking ? <Spinner className="size-3.5" /> : <RotateCw data-icon="inline-start" />}
            {checking
              ? m.settings_mcp_checking({}, { locale })
              : m.settings_mcp_check_again({}, { locale })}
          </Button>
        </>
      }
    >
      {stillFailing ? (
        <p
          role="status"
          className="text-small-body text-destructive"
          data-testid="mcp-issue-panel-still"
        >
          {m.settings_mcp_still_not_working_after_the_check({}, { locale })}
        </p>
      ) : null}
      {suggestion ? <ul className="flex flex-col gap-2">{suggestion}</ul> : null}
      {reason ? (
        <Disclosure label={m.settings_mcp_what_the_server_said({}, { locale })}>
          <MCPCommandBlock>{reason}</MCPCommandBlock>
        </Disclosure>
      ) : null}
    </PopoverPanel>
  );
}
