import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Shield } from "@compozy/ui/icons";

import { Button, ListingRow, MonoId, Time } from "@compozy/ui";

import { terminalGrantLabel } from "../lib/terminal-permission-copy";
import type { TerminalGrant } from "../lib/terminal-grant";

export interface TerminalGrantRowProps {
  grant: TerminalGrant;
  /** What the list calls the grant's agent; `grant.agentName` is its slug or "any agent". */
  agentLabel?: string;
  onRevoke: (grant: TerminalGrant) => void;
}

/**
 * A remembered terminal permission, in the list where every remembered decision
 * lives.
 *
 * The daemon stores a digest of the exact tool input — never the command line
 * or a terminal id — so the row says what the decision covers and shows the
 * digest as the only honest identity.
 */
export function TerminalGrantRow({ grant, agentLabel, onRevoke }: TerminalGrantRowProps) {
  const locale = useLocale();

  const label = terminalGrantLabel(grant, locale);
  return (
    <ListingRow
      data-grant-id={grant.id}
      data-testid={`terminal-grant-row-${grant.id}`}
      interactive={false}
    >
      <ListingRow.Icon>
        <Shield aria-hidden="true" className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>
          <ListingRow.Title>{label}</ListingRow.Title>
        </ListingRow.Name>
        <ListingRow.Meta>
          <MonoId
            copy
            copyLabel={m.terminal_copy_fingerprint({}, { locale })}
            size="sm"
            value={grant.inputDigest}
          />
          <ListingRow.MetaDot />
          <span>{agentLabel ?? grant.agentName}</span>
          <ListingRow.MetaDot />
          <span className="inline-flex items-center gap-1">
            {m.terminal_remembered({}, { locale })}
            <Time className="tabular-nums" iso={grant.grantedAt} />
          </span>
        </ListingRow.Meta>
      </ListingRow.Main>
      <ListingRow.Trail>
        <Button
          aria-label={m.terminal_revoke_label({ label }, { locale })}
          data-testid={`terminal-grant-revoke-${grant.id}`}
          onClick={() => onRevoke(grant)}
          size="sm"
          type="button"
          variant="quiet"
        >
          {m.terminal_revoke({}, { locale })}
        </Button>
      </ListingRow.Trail>
    </ListingRow>
  );
}
