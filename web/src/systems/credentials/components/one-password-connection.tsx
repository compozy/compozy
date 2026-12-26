import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, Button, Section, Spinner, Time } from "@compozy/ui";
import { CircleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import type { SourceConnection } from "../hooks/use-source-connection";
import { failureText } from "../lib/credential-failure";
import { listText } from "../lib/locale-format";
import type { SourceStatus } from "../lib/source-status";
import { visibleText } from "../lib/visible-text";
import type { CredentialSource } from "../types";

import { ConnectSteps } from "./connect-steps";
import { DisconnectDialog } from "./disconnect-dialog";
import { SourceTokenDialog } from "./source-token-dialog";

const PROBLEMS = {
  rejected: m.credentials_source_rejected,
  limited: m.credentials_source_limited,
  offline: m.credentials_source_offline,
  failing: m.credentials_source_failing,
} as const;

export interface OnePasswordConnectionProps {
  connection: SourceConnection;
  /** The name of the computer that has the connection. */
  computer: string;
}

/** The connection of this profile with 1Password, as the computer last read it. */
export function OnePasswordConnection({ connection, computer }: OnePasswordConnectionProps) {
  const locale = useLocale();
  const { source, status } = connection;
  return (
    <Section
      data-status={status}
      data-testid="vault-one-password-connection"
      label={m.credentials_connection({}, { locale })}
    >
      {source && status !== "refused" ? (
        <ConnectedSource connection={connection} source={source} />
      ) : (
        <MissingSource computer={computer} connection={connection} />
      )}
    </Section>
  );
}

function MissingSource({ connection, computer }: OnePasswordConnectionProps) {
  const locale = useLocale();
  switch (connection.status) {
    case "loading":
      return <Spinner aria-label={m.credentials_loading({}, { locale })} />;
    case "refused":
      return (
        <p className="text-form-input leading-normal text-pretty text-fg-2">
          {m.credentials_source_refused({ computer: visibleText(computer) }, { locale })}
        </p>
      );
    case "unreadable":
      return (
        <div className="flex flex-col items-start gap-3">
          <p className="text-form-input text-fg-2" role="alert">
            {m.credentials_source_read_failed({}, { locale })}
          </p>
          <Button onClick={connection.reread} size="sm" type="button" variant="secondary">
            {m.credentials_try_again({}, { locale })}
          </Button>
        </div>
      );
    default:
      return <ConnectSteps connect={token => connection.connect(token, false)} />;
  }
}

function ConnectedSource({
  source,
  connection,
}: {
  source: CredentialSource;
  connection: SourceConnection;
}) {
  const locale = useLocale();
  const items = source.vaults.reduce((total, vault) => total + vault.items, 0);
  const vaults = listText(
    source.vaults.map(vault => visibleText(vault.name)),
    locale
  );
  const count = items.toLocaleString(locale);
  return (
    <div className="flex flex-col gap-3">
      <SourceWarnings connection={connection} source={source} />
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-1.5 text-form-input">
        <dt className="text-subtle">{m.credentials_vaults({}, { locale })}</dt>
        <dd className="wrap-anywhere text-fg">{vaults}</dd>
        <dt className="text-subtle">{m.credentials_items({}, { locale })}</dt>
        <dd className="text-fg tabular-nums">{count}</dd>
        <dt className="text-subtle">{m.credentials_last_check({}, { locale })}</dt>
        <dd className="text-fg">
          <Time iso={source.checked_at} />
        </dd>
      </dl>
      <SourceActions connection={connection} />
    </div>
  );
}

function SourceActions({ connection }: { connection: SourceConnection }) {
  const locale = useLocale();
  const [dialog, setDialog] = useState<"replace" | "disconnect" | null>(null);
  const close = (open: boolean) => {
    if (!open) setDialog(null);
  };
  const { check, status } = connection;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          aria-busy={check.isPending || undefined}
          disabled={check.isPending}
          onClick={check.run}
          size="sm"
          type="button"
          variant="secondary"
        >
          {check.isPending ? <Spinner className="size-3.5" /> : null}
          {m.credentials_check_now({}, { locale })}
        </Button>
        <Button
          onClick={() => setDialog("replace")}
          size="sm"
          type="button"
          variant={status === "rejected" ? "primary" : "secondary"}
        >
          {m.credentials_replace_token({}, { locale })}
        </Button>
        <Button onClick={() => setDialog("disconnect")} size="sm" type="button" variant="ghost">
          {m.credentials_disconnect({}, { locale })}
        </Button>
      </div>
      {/* A failed check normally shows as the state of the connection. */}
      {check.error && status === "connected" ? (
        <p className="text-form-input text-destructive" role="alert">
          {failureText(check.error, m.credentials_check_failed({}, { locale }))}
        </p>
      ) : null}
      <SourceTokenDialog
        confirmLabel={m.credentials_replace_token({}, { locale })}
        description={m.credentials_replace_description({}, { locale })}
        onOpenChange={close}
        open={dialog === "replace"}
        send={token => connection.connect(token, false)}
        title={m.credentials_replace_title({}, { locale })}
      />
      <DisconnectDialog
        disconnect={connection.disconnect}
        onOpenChange={close}
        open={dialog === "disconnect"}
      />
    </>
  );
}

const hasProblem = (status: SourceStatus): status is keyof typeof PROBLEMS => status in PROBLEMS;

function SourceWarnings({
  source,
  connection: { canWrite, status },
}: {
  source: CredentialSource;
  connection: SourceConnection;
}) {
  const locale = useLocale();
  return (
    <>
      {hasProblem(status) ? (
        <Alert variant="warning">
          <CircleAlert aria-hidden="true" />
          <AlertDescription>
            {PROBLEMS[status]({}, { locale })}{" "}
            {status === "limited" && source.last_read_at ? (
              <>
                {m.credentials_last_good_read({}, { locale })}{" "}
                <Time iso={source.last_read_at} mode="absolute" />
              </>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}
      {canWrite ? (
        <Alert role="status" variant="warning">
          <CircleAlert aria-hidden="true" />
          <AlertDescription>{m.credentials_source_can_write({}, { locale })}</AlertDescription>
        </Alert>
      ) : null}
      {source.vaults.length > 1 ? (
        <p className="text-form-label leading-normal text-pretty text-muted-foreground">
          {m.credentials_several_vaults({}, { locale })}
        </p>
      ) : null}
    </>
  );
}
