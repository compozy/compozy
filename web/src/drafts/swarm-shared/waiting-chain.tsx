/**
 * Waiting chain rows ported from AffectUI `critical-path-clean.tsx` ("waits on / unblocks").
 * Renders short avatar-to-avatar rows: "api waits on schema" and highlights transitive chains.
 */
import { ArrowRight } from "@compozy/ui/icons";

import { Eyebrow, Pill, StateGlyph } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import type { WaitingChainRow } from "./fixtures/selectors";

export interface WaitingChainProps {
  rows: readonly WaitingChainRow[];
  onSelectMember?: (memberName: string) => void;
}

export function WaitingChain({ rows, onSelectMember }: WaitingChainProps) {
  if (rows.length === 0) return null;

  return (
    <section
      aria-label="Waiting chain"
      className="flex flex-col gap-2"
      data-slot="swarm-waiting-chain"
    >
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-muted-foreground">Waiting on another member</Eyebrow>
        <span className="text-micro text-subtle tabular-nums">{rows.length}</span>
      </div>

      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {rows.map(row => (
          <li
            className="flex min-h-11 items-center gap-2 rounded-md px-1 py-1.5 transition-colors hover:bg-surface-2"
            key={row.id}
          >
            <StateGlyph size="sm" state="delegated" />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <div className="flex flex-wrap items-center gap-1.5 text-small-body">
                <button
                  className="inline-flex min-w-0 items-center gap-1.5 rounded-xs font-medium text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
                  onClick={() => onSelectMember?.(row.waiter.name)}
                  type="button"
                >
                  <AgentAvatar
                    appearance={{ avatar: "generated", seed: row.waiter.name }}
                    label={row.waiter.name}
                    quietIdle
                    size={18}
                    still
                  />
                  <span className="max-w-36 truncate">{row.waiter.name}</span>
                </button>
                <span className="inline-flex items-center gap-1 text-micro text-subtle">
                  <span>waits on</span>
                  <ArrowRight aria-hidden="true" className="size-3" />
                </span>
                <button
                  className="inline-flex min-w-0 items-center gap-1.5 rounded-xs font-medium text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
                  onClick={() => onSelectMember?.(row.blocker.name)}
                  type="button"
                >
                  <AgentAvatar
                    appearance={{ avatar: "generated", seed: row.blocker.name }}
                    label={row.blocker.name}
                    quietIdle
                    size={18}
                    still
                  />
                  <span className="max-w-36 truncate">{row.blocker.name}</span>
                </button>
              </div>
              <p
                className="m-0 truncate text-micro text-muted-foreground"
                title={row.waiter.statusLine}
              >
                {row.waiter.statusLine}
              </p>
            </div>
            {row.unblocksCount > 1 ? (
              <Pill className="shrink-0" size="xs" tone="neutral">
                unblocks {row.unblocksCount}
              </Pill>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
