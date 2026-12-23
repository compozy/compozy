/** The choices that apply to every case. The open groups of this case follow the first one. */
import { useState } from "react";

/** Types of event that can fold in All events. A problem or a result is never one of them. */
export type Noise = "repeated_signals" | "messages";
export type GroupChoice = "collapsed" | "expanded";

const DEFAULT_NOISE: readonly Noise[] = ["repeated_signals"];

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
  const [noise, setNoise] = useState<ReadonlySet<Noise>>(() => new Set(DEFAULT_NOISE));
  const setGroups = (next: GroupChoice) => {
    chooseGroups(next);
    applyGroups(next);
  };
  const sameNoise =
    noise.size === DEFAULT_NOISE.length && DEFAULT_NOISE.every(item => noise.has(item));
  const changed = groups !== "collapsed" || !sameNoise;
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
          setNoise(new Set(DEFAULT_NOISE));
        }
      : null,
    startOpen: start.startOpen,
  };
}
