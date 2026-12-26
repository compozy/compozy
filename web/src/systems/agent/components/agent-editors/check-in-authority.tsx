import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * U7: standing consent for unattended check-ins. A block that waits says so with Approve; a save
 * that changes the block shows it and approves only on confirm.
 */
import { ShieldAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  ConfirmDialog,
} from "@compozy/ui";

import type { CheckInsEditorModel } from "../../hooks/use-check-ins-editor";
import type { HeartbeatAuthority } from "../../hooks/use-check-in-authority";

function caps(checkIns: HeartbeatAuthority["check_ins"], locale: Locale = getLocale()) {
  const parts = [
    checkIns.max_tool_calls === 1
      ? m.agent_editors_one_tool_call({}, { locale })
      : typeof checkIns.max_tool_calls === "number"
        ? m.agent_editors_max_tool_calls_tool_calls(
            { max_tool_calls: checkIns.max_tool_calls },
            { locale }
          )
        : "",
    checkIns.max_write_calls === 1
      ? m.agent_editors_one_change({}, { locale })
      : typeof checkIns.max_write_calls === "number"
        ? m.agent_editors_max_write_calls_changes(
            { max_write_calls: checkIns.max_write_calls },
            { locale }
          )
        : "",
  ].filter(Boolean);
  return parts.length > 0
    ? m.agent_editors_up_to_value_per_check_in(
        {
          value:
            parts.length === 2
              ? m.agent_editors_caps_and({ first: parts[0]!, second: parts[1]! }, { locale })
              : parts[0]!,
        },
        { locale }
      )
    : null;
}

/** The authority block as the operator approves it: writes, caps, MCP read-only overrides and auto-accepted actions. */
export function AuthorityBlock({ authority }: { authority: HeartbeatAuthority }) {
  const locale = useLocale();

  const writes = authority.check_ins.allow_writes ?? [];
  const overrides = Object.entries(authority.read_only_tools ?? {}).flatMap(([server, tools]) =>
    tools.map(tool => ({ server, tool }))
  );
  const limit = caps(authority.check_ins, locale);
  const auto = authority.actions.filter(action => action.auto_accept);
  return (
    <dl className="flex flex-col gap-2 text-small-body" data-testid="check-in-authority-block">
      <div className="flex flex-col gap-0.5">
        <dt className="font-medium text-fg">
          {m.agent_editors_what_it_can_change({}, { locale })}
        </dt>
        <dd className="text-muted-foreground">
          {writes.length > 0
            ? writes.join(", ")
            : overrides.length > 0
              ? m.agent_editors_no_tools_listed_read_only_overrides_apply_below({}, { locale })
              : m.agent_editors_nothing_reads_only({}, { locale })}
        </dd>
        {limit ? <dd className="text-muted-foreground">{limit}</dd> : null}
      </div>
      {overrides.length > 0 ? (
        <div className="flex flex-col gap-0.5">
          <dt className="font-medium text-fg">
            {m.agent_editors_treated_as_read_only({}, { locale })}
          </dt>
          <dd className="text-muted-foreground">
            {m.agent_editors_these_tools_can_run_in_check_ins_without({}, { locale })}
          </dd>
          {overrides.map(({ server, tool }) => (
            <dd className="text-muted-foreground" key={`${server}:${tool}`}>
              {server}: {tool}
            </dd>
          ))}
        </div>
      ) : null}
      {auto.length > 0 ? (
        <div className="flex flex-col gap-0.5">
          <dt className="font-medium text-fg">
            {m.agent_editors_done_without_asking_you({}, { locale })}
          </dt>
          {auto.map(action => (
            <dd className="text-muted-foreground" key={action.id}>
              <span className="text-fg">{action.title}</span>: {action.instructions}
            </dd>
          ))}
        </div>
      ) : null}
    </dl>
  );
}

/** "Check-in changes need your approval", with the block and Approve; nothing once approved. */
export function CheckInAuthorityNotice({ model }: { model: CheckInsEditorModel }) {
  const locale = useLocale();

  const { current, approve, approving } = model.authority;
  if (current?.status !== "unapproved") return null;
  return (
    <Alert
      aria-label={m.agent_editors_check_in_changes_need_your_approval({}, { locale })}
      role="region"
      variant="warning"
    >
      <ShieldAlert aria-hidden="true" />
      <AlertTitle>{m.agent_editors_check_in_changes_need_your_approval({}, { locale })}</AlertTitle>
      <AlertDescription className="flex flex-col gap-3">
        <p>{m.agent_editors_until_you_approve_them_check_ins_only_read({}, { locale })}</p>
        <AuthorityBlock authority={current} />
      </AlertDescription>
      <AlertActions>
        <Button
          aria-busy={approving || undefined}
          disabled={approving}
          onClick={approve}
          size="sm"
          type="button"
        >
          {m.agent_editors_approve({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

/** Asked by a save that changes the block: approve it with the save, or save it unapproved. */
export function AuthoritySaveConfirm({ model }: { model: CheckInsEditorModel }) {
  const locale = useLocale();

  const { pending } = model.authority;
  return (
    <ConfirmDialog
      body={pending ? <AuthorityBlock authority={pending.authority} /> : null}
      cancelLabel={m.agent_editors_save_without_approving({}, { locale })}
      confirmLabel={m.agent_editors_approve_and_save({}, { locale })}
      description={m.agent_editors_check_ins_run_unattended_approving_lets_them_do({}, { locale })}
      onConfirm={() => pending?.settle(true)}
      onOpenChange={open => {
        if (!open) pending?.settle(false);
      }}
      open={pending !== null}
      title={m.agent_editors_approve_these_check_in_changes({}, { locale })}
      tone="neutral"
    />
  );
}
