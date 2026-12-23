/** The choices that apply to every case. The open groups of this case follow the first one. */
import { useState } from "react";

export type Noise = "quiet" | "repeated";
export type GroupChoice = "collapsed" | "expanded";

const ALL_NOISE: readonly Noise[] = ["quiet", "repeated"];

export interface CaseOptionsModel {
  groups: GroupChoice;
  setGroups: (groups: GroupChoice) => void;
  noise: ReadonlySet<Noise>;
  toggleNoise: (noise: Noise) => void;
  /** `null`: every choice is the default one. */
  reset: (() => void) | null;
  /** The menu is open in the first render. */
  startOpen: boolean;
}

export function useCaseOptions(
  start: { groups: GroupChoice; startOpen: boolean },
  applyGroups: (groups: GroupChoice) => void
): CaseOptionsModel {
  const [groups, chooseGroups] = useState(start.groups);
  const [noise, setNoise] = useState<ReadonlySet<Noise>>(() => new Set(ALL_NOISE));
  const setGroups = (next: GroupChoice) => {
    chooseGroups(next);
    applyGroups(next);
  };
  const changed = groups !== "collapsed" || noise.size !== ALL_NOISE.length;
  return {
    groups,
    setGroups,
    noise,
    toggleNoise: item =>
      setNoise(previous => {
        const next = new Set(previous);
        if (!next.delete(item)) next.add(item);
        return next;
      }),
    reset: changed
      ? () => {
          setGroups("collapsed");
          setNoise(new Set(ALL_NOISE));
        }
      : null,
    startOpen: start.startOpen,
  };
}
