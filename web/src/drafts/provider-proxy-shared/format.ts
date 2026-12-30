/** Times of the draft, relative to the fixed clock of the fixtures. */
import { NOW } from "./fixtures";

const MINUTE = 60_000;

const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" });
const day = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" });

/** "41m", "2h 10m", "3d 1h". */
export function formatWait(at: number): string {
  const minutes = Math.ceil((at - NOW) / MINUTE);
  if (minutes <= 0) return "now";
  if (minutes < 60) return `${minutes}m`;
  if (minutes < 1_440) {
    const rest = minutes % 60;
    return rest ? `${Math.floor(minutes / 60)}h ${rest}m` : `${minutes / 60}h`;
  }
  const hours = Math.floor((minutes % 1_440) / 60);
  return hours ? `${Math.floor(minutes / 1_440)}d ${hours}h` : `${Math.floor(minutes / 1_440)}d`;
}

export function formatClock(at: number): string {
  return clock.format(at);
}

export function formatDay(at: number): string {
  return day.format(at);
}

/** "Jan 2 at 12:41", or "Today at 16:10". */
export function formatMoment(at: number): string {
  const sameDay = new Date(at).toDateString() === new Date(NOW).toDateString();
  return `${sameDay ? "Today" : formatDay(at)} at ${formatClock(at)}`;
}
