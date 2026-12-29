/** Two normal sessions: the character of the provider on the map, and its logo in the lists. */
import { KindIcon, providerKindIconRegistry } from "@compozy/ui";

import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";

import { Character } from "../fleet-view-shared/characters/character";
import type { Species } from "../fleet-view-shared/contract";
import { normalSessionOf, type NormalSession } from "./cast-sessions";
import { Plate } from "./places";

const NORMAL: readonly (NormalSession & { species: Species })[] = [
  { id: "login", title: "Fix the login redirect", provider: "claude", species: "robot" },
  { id: "rebase", title: "Rebase attachments", provider: "codex", species: "monster" },
];
const ACTIONS = sessionLifecycleActionsFixture();
const nothing = () => undefined;

export function NormalSessions() {
  return (
    <section aria-label="Normal sessions" className="border-t border-line py-5">
      <h2 className="pb-3 text-heading font-medium text-fg-strong">Normal sessions</h2>
      <div className="grid gap-3 min-[761px]:grid-cols-2">
        {NORMAL.map(one => {
          const session = normalSessionOf(one);
          return (
            <div
              className="grid grid-cols-[8rem_minmax(0,1fr)] items-center gap-4 rounded-md bg-sunken p-3"
              key={one.id}
            >
              <Character
                className="justify-self-center"
                pose="work"
                size={112}
                species={one.species}
              />
              <div className="flex min-w-0 flex-col items-start gap-3">
                <Plate>
                  <KindIcon
                    aria-hidden="true"
                    className="size-3.5"
                    kind={one.provider}
                    registry={providerKindIconRegistry}
                    tone="muted"
                  />
                  {one.title}
                </Plate>
                <div className="w-full">
                  <SessionListRowView
                    onSelect={nothing}
                    preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
                    runtime={boardRuntimeFixture(session)}
                    session={session}
                    sessionActions={ACTIONS}
                    showActions={false}
                    testIdPrefix={`avatars-${one.id}`}
                  />
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
