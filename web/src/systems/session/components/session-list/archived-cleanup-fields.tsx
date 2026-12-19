import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import {
  Checkbox,
  Field,
  FieldContent,
  FieldDescription,
  FieldLabel,
  Input,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";

import type { CleanupChoiceCounts, CleanupWhat } from "../../lib/archived-cleanup-model";

export function CountBadge({ count }: { count: number }) {
  return (
    <span className="text-meta text-muted-foreground tabular-nums">
      {count.toLocaleString(getLocale())}
    </span>
  );
}

/** One check with its plain consequence and the sessions it alone would remove. */
function CheckRow({
  id,
  label,
  description,
  count,
  checked,
  disabled,
  onCheckedChange,
}: {
  id: string;
  label: string;
  description: string;
  /** Absent until a dry run has counted the range. */
  count?: number;
  checked: boolean;
  disabled: boolean;
  onCheckedChange: (checked: boolean) => void;
}) {
  return (
    <Field className="py-1" orientation="horizontal">
      <Checkbox
        aria-describedby={`${id}-hint`}
        checked={checked}
        data-testid={id}
        disabled={disabled}
        id={id}
        onCheckedChange={next => onCheckedChange(next === true)}
      />
      <FieldContent className="min-w-0">
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <FieldDescription id={`${id}-hint`}>{description}</FieldDescription>
      </FieldContent>
      {count === undefined ? null : <CountBadge count={count} />}
    </Field>
  );
}

/**
 * Everything on top, its two parts hanging from it on the branch the session list draws for child
 * sessions: checking Everything checks and locks them, because deleting a session takes all it
 * holds. Unchecked, the parts thin sessions out instead.
 */
export function WhatChecks({
  what,
  counts,
  disabled,
  onChange,
}: {
  what: CleanupWhat;
  counts?: CleanupChoiceCounts;
  disabled: boolean;
  onChange: (next: Partial<CleanupWhat>) => void;
}) {
  const locale = useLocale();

  const included = m.session_sidebar_included_in_everything({}, { locale });
  return (
    <div
      aria-labelledby="archived-cleanup-what-label"
      className="flex flex-col rounded-lg bg-card px-3 py-1.5 shadow-card"
      data-testid="archived-cleanup-what"
      role="group"
    >
      <CheckRow
        checked={what.everything}
        count={counts?.everything}
        description={m.session_sidebar_archived_sessions_with_their_child_sessions_and_subagents(
          {},
          { locale }
        )}
        disabled={disabled}
        id="archived-cleanup-what-everything"
        label={m.session_sidebar_everything({}, { locale })}
        onCheckedChange={everything => onChange({ everything })}
      />
      {/* The rail continues from the center of Everything's check; each arm lands on a part's check. */}
      <TreeBranch className="-ml-1.25">
        <TreeBranchNode className="pl-1.5 [--branch-arm:0.8125rem]">
          <CheckRow
            checked={what.everything || what.children}
            count={counts?.children}
            description={
              what.everything ? included : m.session_sidebar_the_main_sessions_stay({}, { locale })
            }
            disabled={disabled || what.everything}
            id="archived-cleanup-what-children"
            label={m.session_sidebar_child_sessions({}, { locale })}
            onCheckedChange={children => onChange({ children })}
          />
        </TreeBranchNode>
        <TreeBranchNode className="pl-1.5 [--branch-arm:0.8125rem]">
          <CheckRow
            checked={what.everything || what.subagents}
            count={counts?.subagents}
            description={
              what.everything
                ? included
                : m.session_sidebar_main_and_child_sessions_stay({}, { locale })
            }
            disabled={disabled || what.everything}
            id="archived-cleanup-what-subagents"
            label={m.session_sidebar_subagents({}, { locale })}
            onCheckedChange={subagents => onChange({ subagents })}
          />
        </TreeBranchNode>
      </TreeBranch>
    </div>
  );
}

/** Above the threshold the person types the count; separators are optional. */
export function TypedConfirm({
  total,
  value,
  onChange,
}: {
  total: number;
  value: string;
  onChange: (value: string) => void;
}) {
  const locale = useLocale();

  return (
    <Field>
      <FieldLabel htmlFor="archived-cleanup-typed">
        <span>
          {m.session_sidebar_type({}, { locale })}{" "}
          <span className="tabular-nums">{total.toLocaleString(getLocale())}</span>{" "}
          {m.session_sidebar_to_confirm({}, { locale })}
        </span>
      </FieldLabel>
      <Input
        autoComplete="off"
        data-testid="archived-cleanup-typed"
        id="archived-cleanup-typed"
        inputMode="numeric"
        onChange={event => onChange(event.target.value)}
        placeholder={total.toLocaleString(getLocale())}
        value={value}
      />
    </Field>
  );
}
