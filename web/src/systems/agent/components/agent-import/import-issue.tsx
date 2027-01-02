/** A preview or an import that failed, and the one thing that the person can do about it. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
} from "@compozy/ui";
import { useState } from "react";

import { agentSlugFor } from "../../lib/agent-create-draft";
import type { AgentImportIssue } from "../../lib/agent-import";

/** The name is in use here. The same agent can enter under another one. */
function ImportNameForm({
  suggestion,
  busy,
  onName,
}: {
  suggestion: string;
  busy: boolean;
  onName: (name: string) => void;
}) {
  const locale = useLocale();
  const [typed, setTyped] = useState<string | null>(null);
  const name = typed ?? suggestion;
  const slug = agentSlugFor(name);
  return (
    <form
      className="flex flex-col gap-3 rounded-lg bg-sunken p-4"
      data-testid="agent-import-name"
      onSubmit={event => {
        event.preventDefault();
        if (slug && !busy) onName(slug);
      }}
    >
      <p className="text-body text-pretty text-fg" role="alert">
        {m.agent_import_name_taken({}, { locale })}
      </p>
      <Field>
        <FieldLabel htmlFor="agent-import-name">
          {m.agent_import_name_label({}, { locale })}
        </FieldLabel>
        <Input
          id="agent-import-name"
          onChange={event => setTyped(event.target.value)}
          value={name}
        />
        <FieldDescription>
          {slug
            ? m.agent_import_name_id({ id: slug }, { locale })
            : m.agent_import_name_letters({}, { locale })}
        </FieldDescription>
      </Field>
      <Button className="self-start" disabled={!slug || busy} size="sm" type="submit">
        {m.agent_import_name_submit({}, { locale })}
      </Button>
    </form>
  );
}

const TITLES = {
  plan: {
    expired: m.agent_import_source_gone,
    refused: m.agent_import_source_unreadable,
    failed: m.agent_import_plan_failed,
  },
  apply: {
    expired: m.agent_import_expired,
    refused: m.agent_import_refused,
    failed: m.agent_import_apply_failed,
  },
} as const;

export function ImportIssue({
  issue,
  step,
  suggestion,
  busy,
  onRetry,
  onName,
}: {
  issue: AgentImportIssue | null;
  step: keyof typeof TITLES;
  suggestion: string;
  busy: boolean;
  /** Absent when the person must change the selection first. */
  onRetry?: () => void;
  onName: (name: string) => void;
}) {
  const locale = useLocale();
  if (!issue) return null;
  if (issue === "name") {
    return <ImportNameForm busy={busy} onName={onName} suggestion={suggestion} />;
  }
  return (
    <Alert data-testid="agent-import-issue" variant="destructive">
      <AlertTitle>{TITLES[step][issue]({}, { locale })}</AlertTitle>
      <AlertDescription>{m.agent_import_nothing_written({}, { locale })}</AlertDescription>
      {onRetry ? (
        <AlertAction>
          <Button disabled={busy} onClick={onRetry} size="sm" type="button" variant="secondary">
            {m.agent_import_new_preview({}, { locale })}
          </Button>
        </AlertAction>
      ) : null}
    </Alert>
  );
}
