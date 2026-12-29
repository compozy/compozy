import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, CodeBlock, ListingRow, Pill, Time } from "@compozy/ui";
import { KeyRound, SquareTerminal } from "@compozy/ui/icons";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useRef } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { useSessionName } from "../hooks/use-session-name";
import { accessGroupState } from "../lib/access-group-state";
import {
  accessFieldsText,
  accessItemsText,
  destinationOfUse,
  resultOfUse,
  type UseDestination,
} from "../lib/credential-access";
import { credentialUsesOptions } from "../lib/query-options";
import { visibleText } from "../lib/visible-text";
import type { CredentialUse } from "../types";

import { AccessGroup } from "./access-group";

/** Every use of a field in the last 90 days, newest first. The daemon keeps no value. */
export function CredentialHistory({
  computerId,
  profile,
}: {
  computerId: ComputerId;
  profile: string;
}) {
  const locale = useLocale();
  const list = useRef<HTMLDivElement>(null);
  const read = useInfiniteQuery(credentialUsesOptions(computerId, profile));
  const uses = read.data?.pages.flatMap(page => page.uses);
  const showMore = async () => {
    const next = await read.fetchNextPage();
    // The button leaves with the last page, and the focus must not leave with it.
    if (!next.hasNextPage && !next.isError) list.current?.focus();
  };
  const older = read.hasNextPage || read.isFetchNextPageError;
  return (
    <div
      className="rounded-lg outline-none focus-visible:shadow-focus-ring"
      ref={list}
      tabIndex={-1}
    >
      <AccessGroup
        emptyText={m.credentials_history_none({}, { locale })}
        failedText={m.credentials_history_read_failed({}, { locale })}
        label={m.credentials_history({}, { locale })}
        onRetry={() => void read.refetch()}
        state={accessGroupState(uses?.length, read.isError)}
      >
        {uses?.map(use => (
          <HistoryRow computerId={computerId} key={use.use_id} profile={profile} use={use} />
        ))}
        {older ? (
          <div className="flex flex-wrap items-center gap-3 border-t border-line-soft px-4 py-3">
            <Button
              aria-busy={read.isFetchingNextPage || undefined}
              disabled={read.isFetchingNextPage}
              onClick={() => void showMore()}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.credentials_show_more({}, { locale })}
            </Button>
            {read.isFetchNextPageError ? (
              <p className="text-form-input text-destructive" role="alert">
                {m.credentials_history_read_failed({}, { locale })}
              </p>
            ) : null}
          </div>
        ) : null}
      </AccessGroup>
    </div>
  );
}

function HistoryRow({
  use,
  computerId,
  profile,
}: {
  use: CredentialUse;
  computerId: ComputerId;
  profile: string;
}) {
  const locale = useLocale();
  const session = useSessionName(computerId, profile, use.session_id);
  const destination = destinationOfUse(use.destination);
  const result = resultOfUse(use.result, locale);
  const device = visibleText(use.approved_by.name);
  const Icon = destination.kind === "prompt" ? KeyRound : SquareTerminal;
  return (
    <ListingRow
      className="items-start"
      data-testid={`credential-use-${use.use_id}`}
      interactive={false}
    >
      <ListingRow.Icon>
        <Icon className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>
          <ListingRow.Title>{accessItemsText(use.fields, locale)}</ListingRow.Title>
        </ListingRow.Name>
        <ListingRow.Description>{accessFieldsText(use.fields, locale)}</ListingRow.Description>
        <Destination destination={destination} />
        <ListingRow.Meta>
          <Time iso={use.used_at} mode="absolute" />
          <ListingRow.MetaDot />
          <span>{visibleText(session)}</span>
          {device ? (
            <>
              <ListingRow.MetaDot />
              <span>{m.credentials_approved_on({ device }, { locale })}</span>
            </>
          ) : null}
          {use.error_code ? (
            <>
              <ListingRow.MetaDot />
              {/* i18n-keep: the code is the same in the CLI and the logs */}
              <code className="font-mono">{use.error_code}</code>
            </>
          ) : null}
        </ListingRow.Meta>
      </ListingRow.Main>
      <ListingRow.Trail>
        <Pill size="xs" tone={result.tone}>
          {result.text}
        </Pill>
      </ListingRow.Trail>
    </ListingRow>
  );
}

function Destination({ destination }: { destination: UseDestination }) {
  const locale = useLocale();
  if (destination.kind === "prompt")
    return (
      <p className="mt-0.5 text-small-body wrap-anywhere text-fg-2">
        {destination.program
          ? m.credentials_hidden_prompt_of({ program: destination.program }, { locale })
          : m.credentials_hidden_prompt({}, { locale })}
      </p>
    );
  return (
    <CodeBlock
      className="mt-1.5"
      code={destination.kind === "command" ? destination.command : destination.text}
      copyable={false}
      density="compact"
      truncateLines={3}
      wrapLines
    />
  );
}
