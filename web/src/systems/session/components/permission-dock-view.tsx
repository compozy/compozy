import type { PermissionRequest } from "@compozy/client-core";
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
  agentName: string;
  catalogTitle?: string;
  /** "1/N" when more decisions wait behind this one. */
  countLabel: string | null;
  decide: (decision: PermissionDecision) => void;
  decisionOptions: PermissionDecision[];
  isSubmitting: boolean;
  permission: PermissionRequest;
  subject: string | null;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
  /** Who asks, in place of the tool's mark, when it reached this session from another one. */
  asker?: ReactNode;
  /** Where the ask came from, under the title. */
  origin?: ReactNode;
}

/** The dock's anatomy from resolved props; `PermissionDock` binds the session and the decision. */
export function PermissionDockView({
  agentName,
  asker,
  catalogTitle,
  countLabel,
  decide,
  decisionOptions,
  isSubmitting,
  origin,
  permission,
  subject,
  terminalDetail,
}: PermissionDockViewProps) {
  const locale = useLocale();

  const irreversible = terminalDetail?.kind === "exec" && terminalDetail.risk === "irreversible";
  return (
    <Dock
      data-testid="permission-dock"
      data-permission-action={permission.action || undefined}
      role="region"
      aria-label={m.transcript_cards_permission_required({}, { locale })}
      className="min-w-0 max-h-[50dvh] overflow-y-auto wrap-anywhere"
    >
      <PermissionDockHead
        agentName={agentName}
        asker={asker}
        catalogTitle={catalogTitle}
        countLabel={countLabel}
        origin={origin}
        permission={permission}
        terminalDetail={terminalDetail}
      />
      <PermissionDockBody
        permission={permission}
        subject={subject}
        terminalDetail={terminalDetail}
      />
      <PermissionDockActions
        decide={decide}
        decisionOptions={decisionOptions}
        irreversible={irreversible}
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
  asker,
  catalogTitle,
  countLabel,
  origin,
  permission,
  terminalDetail,
}: Pick<PermissionDockViewProps, "asker" | "countLabel" | "origin" | "permission"> & {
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
          {terminalDetail
            ? terminalAskTitle(terminalDetail, agentName, catalogTitle, locale)
            : genericAskTitle(permission.toolName, agentName, locale)}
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
function genericAskTitle(toolName: string, agentName: string, locale: Locale): string {
  const phrase = toolAskPhrase(toolName, locale);
  if (phrase === null) return toolName;
  const subject =
    agentName === "The agent" ? m.transcript_cards_the_agent({}, { locale }) : agentName;
  return m.transcript_cards_allow_action({ subject, action: phrase }, { locale });
}

function PermissionDockBody({
  permission,
  subject,
  terminalDetail,
}: Pick<PermissionDockViewProps, "permission"> & {
  subject: string | null;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
}) {
  return (
    <Dock.Body>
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
      {/* The protocol action rides on the dock's data-permission-action; only the resource is shown. */}
      {!terminalDetail &&
      permission.resource.trim() &&
      permission.resource.trim() !== subject?.trim() ? (
        <Dock.Meta data-testid="permission-dock-meta">
          <code>{permission.resource}</code>
        </Dock.Meta>
      ) : null}
    </Dock.Body>
  );
}

function PermissionDockActions({
  decide,
  decisionOptions,
  irreversible,
  isSubmitting,
  terminalDetail,
}: {
  decide: (decision: PermissionDecision) => void;
  decisionOptions: PermissionDecision[];
  irreversible: boolean;
  isSubmitting: boolean;
  terminalDetail: ReturnType<typeof terminalPermissionDetail>;
}) {
  const offersRejectOnce = decisionOptions.includes("reject-once");
  const offersRejectAlways = decisionOptions.includes("reject-always");

  return (
    <Dock.Actions className="flex-wrap justify-end border-t border-line pt-3">
      <PermissionRejectActions
        decide={decide}
        isSubmitting={isSubmitting}
        offersRejectAlways={offersRejectAlways}
        offersRejectOnce={offersRejectOnce}
      />
      <PermissionAllowAlwaysAction
        available={decisionOptions.includes("allow-always")}
        decide={decide}
        isSubmitting={isSubmitting}
        terminalDetail={terminalDetail}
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

function PermissionRejectActions({
  decide,
  isSubmitting,
  offersRejectAlways,
  offersRejectOnce,
}: PermissionActionProps & {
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
        {m.transcript_cards_never_allow({}, { locale })}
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
