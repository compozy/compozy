import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { Alert, AlertDescription, Button, Section, Spinner, Time } from "@compozy/ui";
import { CircleAlert } from "@compozy/ui/icons";

import type { ComputerId } from "@/lib/computer-scope";

import { credentialSourceOptions } from "../lib/query-options";
import { sourceStatus, type SourceStatus } from "../lib/source-status";
import { visibleText } from "../lib/visible-text";
import type { CredentialSource } from "../types";

const CONNECT_COMMAND = "compozy credential source connect --token-stdin";

const PROBLEMS = {
  rejected: m.credentials_source_rejected,
  limited: m.credentials_source_limited,
  offline: m.credentials_source_offline,
  failing: m.credentials_source_failing,
} as const;

/** The connection of this profile with 1Password, as the computer last read it. */
export function OnePasswordConnection({
  computerId,
  profile,
}: {
  computerId: ComputerId;
  profile: string;
}) {
  const locale = useLocale();
  const { data, error, refetch } = useQuery(credentialSourceOptions(computerId, profile, true));
  const status = sourceStatus(data, error !== null);
  return (
    <Section
      data-status={status}
      data-testid="vault-one-password-connection"
      label={m.credentials_connection({}, { locale })}
    >
      {data?.source ? (
        <ConnectedSource source={data.source} status={status} />
      ) : (
        <MissingSource onRetry={() => void refetch()} status={status} />
      )}
    </Section>
  );
}

function MissingSource({ status, onRetry }: { status: SourceStatus; onRetry: () => void }) {
  const locale = useLocale();
  if (status === "loading") return <Spinner aria-label={m.credentials_loading({}, { locale })} />;
  if (status === "unreadable")
    return (
      <div className="flex flex-col items-start gap-3">
        <p className="text-form-input text-fg-2" role="alert">
          {m.credentials_source_read_failed({}, { locale })}
        </p>
        <Button onClick={onRetry} size="sm" type="button" variant="secondary">
          {m.credentials_try_again({}, { locale })}
        </Button>
      </div>
    );
  return (
    <div className="flex flex-col gap-2 text-form-input leading-normal text-fg-2">
      <p>{m.credentials_not_connected({}, { locale })}</p>
      <code className="w-fit max-w-full rounded-sm bg-sunken px-2 py-1 font-mono text-meta wrap-anywhere select-all">
        {CONNECT_COMMAND}
      </code>
    </div>
  );
}

function ConnectedSource({ source, status }: { source: CredentialSource; status: SourceStatus }) {
  const locale = useLocale();
  const items = source.vaults.reduce((total, vault) => total + vault.items, 0);
  const vaults = new Intl.ListFormat(locale).format(
    source.vaults.map(vault => visibleText(vault.name))
  );
  const count = items.toLocaleString(locale);
  return (
    <div className="flex flex-col gap-3">
      <SourceProblem checkedAt={source.checked_at} status={status} />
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
    </div>
  );
}

function SourceProblem({ status, checkedAt }: { status: SourceStatus; checkedAt: string }) {
  const locale = useLocale();
  if (!(status in PROBLEMS)) return null;
  const text = PROBLEMS[status as keyof typeof PROBLEMS];
  return (
    <Alert variant="warning">
      <CircleAlert aria-hidden="true" />
      <AlertDescription>
        {text({}, { locale })}{" "}
        {status === "limited" ? (
          <>
            {m.credentials_last_good_read({}, { locale })} <Time iso={checkedAt} mode="absolute" />
          </>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}
