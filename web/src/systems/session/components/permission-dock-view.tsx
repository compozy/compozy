import {
  isReachRequest,
  permissionParameters,
  type IncompletePermission,
  type PermissionParameter,
  type PermissionRequest,
} from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { ChevronUp, SquareTerminal } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  ButtonGroup,
  Dock,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
  KindIcon,
} from "@compozy/ui";

import { ApprovalParameters } from "@/systems/terminal/components/approval-parameters";
import { TerminalApprovalDetail } from "@/systems/terminal/components/terminal-approval-detail";
import {
  terminalAlwaysAllowLabel,
  terminalAskTitle,
  terminalRejectOnceLabel,
} from "@/systems/terminal/lib/terminal-permission-copy";
import type { terminalPermissionDetail } from "@/systems/terminal/lib/terminal-permission";

import { SESSION_FOCUS_TARGET } from "../lib/session-focus-target";
import { getToolIcon, resolveRegisteredToolName, toolAskPhrase } from "../lib/tool-labels";
import type { PermissionDecision } from "../adapters/session-api";

export interface PermissionDockViewProps {
  onActivate?: () => void;
  agentName: string;
  /** What the agent asks to do with a desktop app, with the name of the app. */
  appAction?: string | null;
  catalogTitle?: string;
  /** "1/N" when more decisions wait behind this one. */
  countLabel: string | null;
  decide: (decision: PermissionDecision) => void;
  decisionOptions: PermissionDecision[];
  isSubmitting: boolean;
  permission: PermissionRequest;
  /** Where the agent wants to work, when the ask is about a place outside its project. */
  place?: string | null;
  subject: string | null;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
  /** Who asks, in place of the tool's mark, when it reached this session from another one. */
  asker?: ReactNode;
  /** Where the ask came from, under the title. */
  origin?: ReactNode;
}

/** The dock's anatomy from resolved props; `PermissionDock` binds the session and the decision. */
export function PermissionDockView({
  onActivate,
  agentName,
  appAction,
  asker,
  catalogTitle,
  countLabel,
  decide,
  decisionOptions,
  isSubmitting,
  origin,
  permission,
  place,
  subject,
  terminalDetail,
}: PermissionDockViewProps) {
  const locale = useLocale();

  const irreversible = terminalDetail?.kind === "exec" && terminalDetail.risk === "irreversible";
  return (
    <Dock
      data-testid="permission-dock"
      onFocusCapture={onActivate}
      onClickCapture={onActivate}
      data-permission-action={permission.action || undefined}
      role="region"
      aria-label={m.transcript_cards_permission_required({}, { locale })}
      className="min-w-0 max-h-[50dvh] overflow-y-auto wrap-anywhere"
    >
      <PermissionDockHead
        agentName={agentName}
        appAction={appAction}
        asker={asker}
        catalogTitle={catalogTitle}
        countLabel={countLabel}
        origin={origin}
        permission={permission}
        place={place}
        terminalDetail={terminalDetail}
      />
      <PermissionDockBody
        permission={permission}
        place={place}
        subject={subject}
        terminalDetail={terminalDetail}
      />
      <PermissionDockActions
        decide={decide}
        decisionOptions={decisionOptions}
        irreversible={irreversible}
        isReach={isReachRequest(permission)}
        isSubmitting={isSubmitting}
        terminalDetail={terminalDetail}
      />
      {isSubmitting ? (
        <Dock.Status role="status" data-testid="permission-dock-status">
          {m.transcript_cards_submitting_decision({}, { locale })}
        </Dock.Status>
      ) : null}
    </Dock>
  );
}

function PermissionDockHead({
  agentName,
  appAction,
  asker,
  catalogTitle,
  countLabel,
  origin,
  permission,
  place,
  terminalDetail,
}: Pick<
  PermissionDockViewProps,
  "appAction" | "asker" | "countLabel" | "origin" | "permission" | "place"
> & {
  agentName: string;
  catalogTitle?: string;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
}) {
  const locale = useLocale();

  return (
    <Dock.Head className="flex-nowrap">
      {asker ?? (
        <KindIcon
          data-testid="permission-dock-well"
          icon={
            terminalDetail
              ? SquareTerminal
              : getToolIcon(
                  resolveRegisteredToolName(permission.toolId ?? permission.toolName),
                  permission.toolInput
                )
          }
          tone="well"
        />
      )}
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <Dock.Title data-testid="permission-dock-title" title={permission.toolId ?? undefined}>
          {place
            ? m.transcript_cards_reach_title({ agent: agentName, place }, { locale })
            : terminalDetail
              ? terminalAskTitle(terminalDetail, agentName, catalogTitle, locale)
              : genericAskTitle(permission.toolName, agentName, locale, appAction)}
        </Dock.Title>
        {origin}
      </span>
      {countLabel ? (
        <Dock.Count className="shrink-0 self-start text-subtle" data-testid="permission-dock-count">
          {countLabel}
        </Dock.Count>
      ) : null}
    </Dock.Head>
  );
}

/** "Allow Claude to edit file?" for known or raw tool ids; a readable runtime title leads as is. */
function genericAskTitle(
  toolName: string,
  agentName: string,
  locale: Locale,
  appAction?: string | null
): string {
  const phrase = appAction ?? toolAskPhrase(toolName, locale);
  if (phrase === null) return toolName;
  const subject =
    agentName === "The agent" ? m.transcript_cards_the_agent({}, { locale }) : agentName;
  return m.transcript_cards_allow_action({ subject, action: phrase }, { locale });
}

/**
 * The fields that the subject does not show. The subject is one command or one resource, or else
 * the full input as text.
 */
function hiddenParameters(
  { toolInput, resource }: PermissionRequest,
  subject: string | null
): PermissionParameter[] {
  const command = typeof toolInput.command === "string" ? toolInput.command.trim() : "";
  if (command) return permissionParameters(toolInput, subject === command ? ["command"] : []);
  // Without a command and a resource, the subject is the full input.
  if (!resource.trim()) return [];
  return permissionParameters(toolInput).filter(({ value }) => value !== resource.trim());
}

/** Why the dock does not offer to allow the request, with the fields that the daemon hides. */
function IncompleteNotice({ incomplete }: { incomplete: IncompletePermission }) {
  const locale = useLocale();

  const fields = incomplete.hiddenFields.join(", ");
  return (
    <Dock.Meta className="text-warning" data-testid="permission-dock-incomplete" role="status">
      {fields
        ? m.transcript_cards_action_hidden_fields({ fields }, { locale })
        : m.transcript_cards_action_incomplete({}, { locale })}
    </Dock.Meta>
  );
}

function PermissionDockBody({
  permission,
  place,
  subject,
  terminalDetail,
}: Pick<PermissionDockViewProps, "permission" | "place"> & {
  subject: string | null;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
}) {
  const locale = useLocale();

  return (
    <Dock.Body>
      {place ? (
        <Dock.Meta data-testid="permission-dock-reach-action">
          {m.transcript_cards_reach_action(
            { action: toolAskPhrase(permission.toolName, locale) ?? permission.toolName },
            { locale }
          )}
        </Dock.Meta>
      ) : null}
      {terminalDetail ? (
        <TerminalApprovalDetail detail={terminalDetail} />
      ) : subject ? (
        <Dock.Pre
          tabIndex={0}
          className="focus-visible:shadow-focus-inset focus-visible:outline-none"
          data-testid="permission-dock-subject"
        >
          {subject}
        </Dock.Pre>
      ) : null}
      {terminalDetail ? null : (
        <ApprovalParameters parameters={hiddenParameters(permission, subject)} />
      )}
      {/* The protocol action rides on the dock's data-permission-action; only the resource is shown. */}
      {!terminalDetail &&
      permission.resource.trim() &&
      permission.resource.trim() !== subject?.trim() ? (
        <Dock.Meta data-testid="permission-dock-meta">
          <code className="whitespace-pre-wrap">{permission.resource}</code>
        </Dock.Meta>
      ) : null}
      {permission.incomplete ? <IncompleteNotice incomplete={permission.incomplete} /> : null}
    </Dock.Body>
  );
}

function PermissionDockActions({
  decide,
  decisionOptions,
  irreversible,
  isReach,
  isSubmitting,
  terminalDetail,
}: {
  decide: (decision: PermissionDecision) => void;
  decisionOptions: PermissionDecision[];
  irreversible: boolean;
  isReach: boolean;
  isSubmitting: boolean;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
}) {
  const offersRejectOnce = decisionOptions.includes("reject-once");
  const offersRejectAlways = decisionOptions.includes("reject-always");

  return (
    <Dock.Actions className="flex-wrap justify-end border-t border-line pt-3">
      <PermissionRejectActions
        decide={decide}
        isReach={isReach}
        isSubmitting={isSubmitting}
        offersRejectAlways={offersRejectAlways}
        offersRejectOnce={offersRejectOnce}
      />
      <PermissionAllowAlwaysAction
        available={decisionOptions.includes("allow-always")}
        decide={decide}
        isSubmitting={isSubmitting}
        // A remembered reach covers the place, not one command.
        terminalDetail={isReach ? null : terminalDetail}
      />
      <PermissionAllowSessionAction
        available={decisionOptions.includes("allow-session")}
        decide={decide}
        isSubmitting={isSubmitting}
      />
      <PermissionAllowOnceAction
        available={decisionOptions.includes("allow-once")}
        decide={decide}
        irreversible={irreversible}
        isSubmitting={isSubmitting}
      />
    </Dock.Actions>
  );
}

interface PermissionActionProps {
  decide: (decision: PermissionDecision) => void;
  isSubmitting: boolean;
}

function PermissionAllowOnceAction({
  available,
  decide,
  irreversible,
  isSubmitting,
}: PermissionActionProps & { available: boolean; irreversible: boolean }) {
  const locale = useLocale();

  if (!available) return null;
  return (
    <Button
      variant={irreversible ? "destructive" : "primary"}
      disabled={isSubmitting}
      onClick={() => decide("allow-once")}
      aria-keyshortcuts="1"
      kbd="1"
      data-testid="permission-allow-once"
      data-focus-target={SESSION_FOCUS_TARGET.permissionAllowOnce}
    >
      {m.transcript_cards_allow_once({}, { locale })}
    </Button>
  );
}

function PermissionAllowAlwaysAction({
  available,
  decide,
  isSubmitting,
  terminalDetail,
}: PermissionActionProps & {
  available: boolean;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
}) {
  const locale = useLocale();

  if (!available) return null;
  return (
    <Button
      variant="secondary"
      disabled={isSubmitting}
      onClick={() => decide("allow-always")}
      aria-keyshortcuts="2"
      kbd="2"
      data-testid="permission-allow-always"
    >
      {terminalDetail
        ? terminalAlwaysAllowLabel(terminalDetail, locale)
        : m.transcript_cards_always_allow({}, { locale })}
    </Button>
  );
}

function PermissionAllowSessionAction({
  available,
  decide,
  isSubmitting,
}: PermissionActionProps & { available: boolean }) {
  const locale = useLocale();

  if (!available) return null;
  return (
    <Button
      variant="secondary"
      disabled={isSubmitting}
      onClick={() => decide("allow-session")}
      aria-keyshortcuts="5"
      kbd="5"
      data-testid="permission-allow-session"
    >
      {m.transcript_cards_allow_for_this_session({}, { locale })}
    </Button>
  );
}

function PermissionRejectActions({
  decide,
  isReach,
  isSubmitting,
  offersRejectAlways,
  offersRejectOnce,
}: PermissionActionProps & {
  isReach: boolean;
  offersRejectAlways: boolean;
  offersRejectOnce: boolean;
}) {
  const locale = useLocale();

  if (!offersRejectOnce) {
    return offersRejectAlways ? (
      <Button
        variant="secondary"
        disabled={isSubmitting}
        onClick={() => decide("reject-always")}
        aria-keyshortcuts="4"
        kbd="4"
        data-testid="permission-reject-always"
      >
        {/* The rejection of a place lasts for one session, so it is not "never". */}
        {isReach
          ? m.transcript_cards_reject({}, { locale })
          : m.transcript_cards_never_allow({}, { locale })}
      </Button>
    ) : null;
  }

  return (
    <ButtonGroup className="gap-px">
      <Button
        variant="secondary"
        disabled={isSubmitting}
        onClick={() => decide("reject-once")}
        aria-keyshortcuts="3"
        kbd="3"
        data-testid="permission-reject-once"
      >
        {terminalRejectOnceLabel(locale)}
      </Button>
      {offersRejectAlways ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                size="icon"
                variant="secondary"
                className="group/reject-menu"
                disabled={isSubmitting}
                aria-label={m.transcript_cards_more_decline_options({}, { locale })}
                data-testid="permission-reject-menu-trigger"
              />
            }
          >
            <ChevronUp
              aria-hidden="true"
              className="size-3 transition-transform duration-slow ease-out group-aria-expanded/reject-menu:rotate-180 motion-reduce:transition-none"
            />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" data-testid="permission-reject-menu" side="top">
            <DropdownMenuItem
              data-testid="permission-reject-always"
              disabled={isSubmitting}
              onClick={() => decide("reject-always")}
              variant="destructive"
            >
              {m.transcript_cards_never_allow({}, { locale })}
              <DropdownMenuShortcut>4</DropdownMenuShortcut>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </ButtonGroup>
  );
}
