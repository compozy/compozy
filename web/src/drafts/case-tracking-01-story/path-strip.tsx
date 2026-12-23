/** The whole path on one line, so it reads before any scroll. Each stop jumps to its chapter. */
import { EvidenceLine, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import { outcomesOf, pathStops } from "../case-tracking-shared/selectors";

export function PathStrip({ data, onJump }: { data: Case; onJump: (stepId: string) => void }) {
  return (
    <nav
      aria-label="Path of this case"
      className="-mx-1 overflow-x-auto rounded-lg bg-sunken p-1.5"
    >
      <ol className="m-0 flex w-max list-none items-center p-0">
        {pathStops(data).map(stop => {
          const bad = outcomesOf(stop.group).filter(item => item.status !== "completed");
          return (
            <li className="flex items-center" key={stop.step.id}>
              {stop.inbound ? <EvidenceLine evidence={stop.inbound.evidence} /> : null}
              <button
                className="flex h-9 items-center gap-1.5 rounded-md px-1.5 text-small-body font-medium text-fg outline-none transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring"
                onClick={() => onJump(stop.step.id)}
                type="button"
              >
                <StepFace size={20} step={stop.step} />
                {stop.step.label}
                {bad.map(item => (
                  <span
                    className="inline-flex items-center gap-0.5 text-xs font-normal text-muted-foreground tabular-nums"
                    key={item.status}
                  >
                    <OutcomeMark className="size-3" status={item.status} />
                    {item.count}
                  </span>
                ))}
              </button>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
