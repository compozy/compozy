import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Check, ListChecks, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Pill,
  RadioCardGroup,
  Spinner,
  type RadioCardGroupOption,
} from "@compozy/ui";

import type { LinkedActions } from "../../../hooks/use-linked-actions";
import type { LinkedActionBlock, LinkedActionOption } from "../../../lib/automation-linked-action";
import { OpenHeartbeatButton, type HeartbeatOwner } from "../../open-heartbeat-button";

/** Not a valid action ID, so no action of the agent can have it. */
const NO_ACTION = "@none";
const LABEL_ID = "automation-then-run-label";
const CARD = { className: "px-3.5 py-3", titleClassName: "whitespace-normal" };

interface ActionAgent extends HeartbeatOwner {
  label: string;
}

interface ThenRunProps {
  agent: ActionAgent;
  /** The chosen action, or `""`. */
  action: string;
  actions: LinkedActions;
  onActionChange: (action: string) => void;
}

/** Then run: one action of HEARTBEAT.md that this schedule may run without a question. */
export function ThenRun({ agent, action, actions, onActionChange }: ThenRunProps) {
  const locale = useLocale();
  return (
    <Field data-testid="automation-then-run">
      <FieldLabel id={LABEL_ID}>{m.automation_then_run({}, { locale })}</FieldLabel>
      <FieldDescription>{m.automation_then_run_hint({}, { locale })}</FieldDescription>
      <ActionList action={action} actions={actions} agent={agent} onActionChange={onActionChange} />
      <ActionNotice agent={agent} block={actions.block} />
    </Field>
  );
}

function ActionList({ agent, action, actions, onActionChange }: ThenRunProps) {
  const locale = useLocale();
  if (actions.isLoading) {
    return (
      <FieldDescription className="inline-flex items-center gap-1.5">
        <Spinner className="size-3" />
        {m.automation_actions_reading({}, { locale })}
      </FieldDescription>
    );
  }
  if (actions.isError) return <ActionsUnread agent={agent} onRetry={actions.onRetry} />;
  if (actions.options.length === 0 && action === "") return <NoActions agent={agent} />;
  return (
    <RadioCardGroup<string>
      aria-labelledby={LABEL_ID}
      className="grid-cols-1 gap-2"
      onValueChange={next => onActionChange(next === NO_ACTION ? "" : next)}
      options={[
        {
          ...CARD,
          value: NO_ACTION,
          title: m.automation_action_none({}, { locale }),
          description: m.automation_action_none_hint({}, { locale }),
          "data-testid": "automation-action-none",
        },
        ...actions.options.map(option => actionCard(option, locale)),
        ...(actions.block === "missing" ? [missingCard(action, locale)] : []),
      ]}
      value={action || NO_ACTION}
    />
  );
}

function actionCard(
  option: LinkedActionOption,
  locale: ReturnType<typeof useLocale>
): RadioCardGroupOption<string> {
  return {
    ...CARD,
    value: option.id,
    title: option.title,
    description: <span className="line-clamp-2">{option.instructions}</span>,
    badge: option.block ? (
      <Pill tone="warning">{m.automation_action_needs_permission({}, { locale })}</Pill>
    ) : (
      <Pill tone="neutral">
        <Check aria-hidden="true" />
        {m.automation_action_allowed({}, { locale })}
      </Pill>
    ),
    "data-testid": `automation-action-${option.id}`,
  };
}

function missingCard(
  action: string,
  locale: ReturnType<typeof useLocale>
): RadioCardGroupOption<string> {
  return {
    ...CARD,
    value: action,
    title: action,
    description: m.automation_action_gone({}, { locale }),
    badge: (
      <Pill tone="warning">
        <TriangleAlert aria-hidden="true" />
        {m.automation_action_not_found({}, { locale })}
      </Pill>
    ),
    "data-testid": "automation-action-missing",
  };
}

function NoActions({ agent }: { agent: ActionAgent }) {
  const locale = useLocale();
  return (
    <Alert data-testid="automation-no-actions" variant="neutral">
      <ListChecks aria-hidden="true" className="size-4" />
      <AlertTitle>{m.automation_no_actions({ agent: agent.label }, { locale })}</AlertTitle>
      <AlertDescription>{m.automation_no_actions_hint({}, { locale })}</AlertDescription>
      <AlertActions>
        <OpenHeartbeatButton agent={agent} />
      </AlertActions>
    </Alert>
  );
}

function ActionsUnread({ agent, onRetry }: { agent: ActionAgent; onRetry: () => void }) {
  const locale = useLocale();
  return (
    <Alert data-testid="automation-actions-error" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{m.automation_actions_unread({ agent: agent.label }, { locale })}</AlertTitle>
      <AlertActions>
        <Button onClick={onRetry} size="xs" type="button" variant="secondary">
          {m.automation_try_again({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

/** What stops the chosen action, and where a person can allow it. */
function ActionNotice({ agent, block }: { agent: ActionAgent; block: LinkedActionBlock | null }) {
  const locale = useLocale();
  if (!block) return null;
  if (block === "missing") {
    return (
      <FieldDescription className="text-warning">
        {m.automation_action_gone_hint({}, { locale })}
      </FieldDescription>
    );
  }
  return (
    <Alert data-testid="automation-action-permission" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>
        {block === "approval"
          ? m.automation_action_approval({ agent: agent.label }, { locale })
          : m.automation_action_consent({}, { locale })}
      </AlertTitle>
      <AlertDescription>
        {block === "approval"
          ? m.automation_action_approval_hint({}, { locale })
          : m.automation_action_consent_hint({}, { locale })}
      </AlertDescription>
      <AlertActions>
        <OpenHeartbeatButton agent={agent} />
      </AlertActions>
    </Alert>
  );
}
