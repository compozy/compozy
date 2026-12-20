import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S14: a short list of exceptions, closed until someone needs one. */
import { Plus, X } from "@compozy/ui/icons";
import { useId } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Eyebrow,
  FieldHeader,
  FormSection,
  HelpTip,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@compozy/ui";

import {
  permissionRuleKinds,
  PERMISSION_RULE_LIMIT,
  permissionRuleKindLabel,
  type PermissionRuleDecision,
  type PermissionRuleDraft,
} from "../../lib/agent-permission-rules";

function kindOptions(current: string, locale: Locale) {
  const kinds = permissionRuleKinds(locale);
  return kinds.some(kind => kind.value === current)
    ? kinds
    : [...kinds, { value: current, label: current }];
}

function RuleRow({
  rule,
  invalid,
  describedBy,
  disabled,
  onChange,
  onRemove,
}: {
  rule: PermissionRuleDraft;
  invalid: boolean;
  /** Id of the message that explains why this row can't be saved. */
  describedBy?: string;
  disabled: boolean;
  onChange: (rule: PermissionRuleDraft) => void;
  onRemove: () => void;
}) {
  const locale = useLocale();

  return (
    <li
      className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2 @max-lg/rules:border-b @max-lg/rules:border-line-soft @max-lg/rules:pb-3 @lg/rules:grid-cols-[9rem_minmax(0,1fr)_7rem_auto]"
      data-testid="agent-permission-rule"
    >
      <Select
        disabled={disabled}
        onValueChange={value => onChange({ ...rule, kind: String(value) })}
        value={rule.kind}
      >
        <SelectTrigger
          aria-label={m.agent_editors_action({}, { locale })}
          className="min-w-0 w-full @max-lg/rules:col-span-full"
          size="sm"
        >
          <SelectValue>{permissionRuleKindLabel(rule.kind, locale)}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {kindOptions(rule.kind, locale).map(kind => (
            <SelectItem key={kind.value} value={kind.value}>
              {kind.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Input
        aria-describedby={invalid ? describedBy : undefined}
        aria-invalid={invalid || undefined}
        aria-label={m.agent_editors_folder_or_file({}, { locale })}
        className="font-mono @max-lg/rules:col-span-full"
        disabled={disabled}
        onChange={event => onChange({ ...rule, path: event.target.value })}
        placeholder={m.agent_editors_anywhere({}, { locale })}
        value={rule.path}
      />
      <Select
        disabled={disabled}
        onValueChange={value =>
          onChange({ ...rule, decision: value === "deny" ? "deny" : "allow" })
        }
        value={rule.decision}
      >
        <SelectTrigger
          aria-label={m.agent_editors_decision({}, { locale })}
          className="w-full"
          size="sm"
        >
          <SelectValue>
            {rule.decision === "allow"
              ? m.agent_editors_allow({}, { locale })
              : m.agent_editors_never({}, { locale })}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={"allow" satisfies PermissionRuleDecision}>
            {m.agent_editors_allow({}, { locale })}
          </SelectItem>
          <SelectItem value={"deny" satisfies PermissionRuleDecision}>
            {m.agent_editors_never({}, { locale })}
          </SelectItem>
        </SelectContent>
      </Select>
      {disabled ? (
        <span aria-hidden="true" className="size-7" />
      ) : (
        <Button
          aria-label={m.agent_editors_remove_exception({}, { locale })}
          onClick={onRemove}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      )}
    </li>
  );
}

export function PermissionRulesSection({
  rules,
  invalid,
  readOnly,
  onChange,
}: {
  rules: readonly PermissionRuleDraft[];
  /** The first rule that can't be saved, and why. */
  invalid: { id: string; message: string } | null;
  readOnly: boolean;
  onChange: (rules: PermissionRuleDraft[]) => void;
}) {
  const locale = useLocale();

  const messageId = useId();
  const atLimit = rules.length >= PERMISSION_RULE_LIMIT;
  const add = () =>
    onChange([...rules, { id: crypto.randomUUID(), kind: "edit", path: "", decision: "allow" }]);
  return (
    <FormSection
      data-testid="agent-permission-rules"
      help={m.agent_editors_only_you_can_change_these_child_sessions_follow({}, { locale })}
      title={m.agent_editors_exceptions({}, { locale })}
    >
      {rules.length > 0 ? (
        <div className="@container/rules flex min-w-0 flex-col gap-2">
          <div className="hidden grid-cols-[9rem_minmax(0,1fr)_7rem_auto] items-center gap-2 @lg/rules:grid">
            <Eyebrow className="text-subtle">{m.agent_editors_action({}, { locale })}</Eyebrow>
            <FieldHeader>
              <Eyebrow className="text-subtle">
                {m.agent_editors_folder_or_file({}, { locale })}
              </Eyebrow>
              <HelpTip label={m.agent_editors_about_path_patterns({}, { locale })}>
                {m.agent_editors_leave_blank_to_match_anywhere_in_the_project({}, { locale })}
              </HelpTip>
            </FieldHeader>
            <FieldHeader>
              <Eyebrow className="text-subtle">{m.agent_editors_decision({}, { locale })}</Eyebrow>
              <HelpTip label={m.agent_editors_about_exception_precedence({}, { locale })}>
                {m.agent_editors_never_rules_override_allow_rules_when_two_exceptions(
                  {},
                  { locale }
                )}
              </HelpTip>
            </FieldHeader>
            <span aria-hidden="true" className="size-7" />
          </div>
          <ul
            aria-label={m.agent_editors_exceptions({}, { locale })}
            className="flex min-w-0 flex-col gap-2"
          >
            {rules.map(rule => (
              <RuleRow
                disabled={readOnly}
                describedBy={messageId}
                invalid={rule.id === invalid?.id}
                key={rule.id}
                onChange={next => onChange(rules.map(item => (item.id === rule.id ? next : item)))}
                onRemove={() => onChange(rules.filter(item => item.id !== rule.id))}
                rule={rule}
              />
            ))}
          </ul>
        </div>
      ) : null}
      {invalid ? (
        <p className="text-small-body text-destructive" id={messageId} role="alert">
          {invalid.message}
        </p>
      ) : null}
      {readOnly ? null : atLimit ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_editors_thats_the_most_it_can_have({}, { locale })}
          {PERMISSION_RULE_LIMIT}
          {m.agent_editors_exceptions_9({}, { locale })}
        </p>
      ) : (
        <div>
          <Button onClick={add} size="sm" type="button" variant="secondary">
            <Plus aria-hidden="true" />
            {m.agent_editors_add_an_exception({}, { locale })}
          </Button>
        </div>
      )}
      {rules.length > 0 ? (
        <Alert data-testid="agent-permission-rules-coverage">
          <AlertDescription>
            {m.agent_editors_exceptions_apply_when_the_provider_asks_first_they({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
    </FormSection>
  );
}
