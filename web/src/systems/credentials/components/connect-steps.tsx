import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, CodeBlock, Spinner } from "@compozy/ui";
import { useId } from "react";

import { useTokenForm } from "../hooks/use-token-form";
import type { SourceChange } from "../lib/source-change";

import { SourceTokenField } from "./source-token-field";

const COMMANDS = [
  { text: m.credentials_step_vault, command: "op vault create Agents" },
  {
    text: m.credentials_step_items,
    command: 'op item move "AWS Production" --current-vault Private --destination-vault Agents',
  },
  {
    text: m.credentials_step_account,
    command: "op service-account create compozy-agents --vault Agents:read_items --expires-in 90d",
  },
] as const;

/** The way from no connection to one: three commands, then the token. */
export function ConnectSteps({ connect }: { connect: (token: string) => Promise<SourceChange> }) {
  const locale = useLocale();
  const id = useId();
  const form = useTokenForm(connect);
  return (
    <form
      onSubmit={event => {
        event.preventDefault();
        form.submit();
      }}
    >
      <ol className="m-0 flex list-decimal flex-col gap-4 ps-5 text-form-input leading-normal text-fg-2">
        {COMMANDS.map(({ command, text }) => (
          <li key={command}>
            <p className="mb-1.5">{text({}, { locale })}</p>
            <CodeBlock code={command} density="compact" wrapLines />
          </li>
        ))}
        <li>
          <p className="mb-2">{m.credentials_step_token({}, { locale })}</p>
          <div className="flex flex-col items-start gap-3">
            <div className="w-full">
              <SourceTokenField form={form} id={id} />
            </div>
            <Button
              aria-busy={form.sending || undefined}
              disabled={!form.canSubmit}
              size="sm"
              type="submit"
              variant="primary"
            >
              {form.sending ? <Spinner className="size-3.5" /> : null}
              {m.credentials_connect({}, { locale })}
            </Button>
          </div>
        </li>
      </ol>
    </form>
  );
}
