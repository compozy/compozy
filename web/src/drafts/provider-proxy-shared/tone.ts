import { limitTone, type AccountLimit, type LimitTone } from "./model";

const TONE_INK: Record<LimitTone, string> = {
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
};

/** The ink of a remaining percent; an old or unknown number has no tone. */
export function limitInk(remaining: number | null, stale: boolean): string {
  return stale || remaining === null ? "text-muted-foreground" : TONE_INK[limitTone(remaining)];
}

export function limitText({ remaining }: Pick<AccountLimit, "remaining">): string {
  return remaining === null ? "Unknown" : `${remaining}%`;
}
