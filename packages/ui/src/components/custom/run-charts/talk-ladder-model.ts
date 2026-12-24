/** Pure model of the ladder: which participants have a column, and where each message starts and ends. */
import type { TalkMessage, TalkParticipant } from "./talk-types";

/** The text keeps at least this width. A drawing that needs more room does not show. */
const TEXT_MIN_PX = 140;
/** Clock column and gaps. */
const FRAME_PX = 68;
const DRAWING_SHARE = 0.48;
const COLUMN_PX = { min: 22, max: 46 };
const MIN_COLUMNS = 6;

export interface LadderColumns {
  participants: readonly TalkParticipant[];
  /** Participants without a column of their own. They share the last column. */
  rest: readonly TalkParticipant[];
  column: number;
  width: number;
  xOf: (id: string) => number;
}

/** `null` when the drawing has no room. The rows then show only their text. */
export function ladderColumns(
  participants: readonly TalkParticipant[],
  messages: readonly TalkMessage[],
  width: number
): LadderColumns | null {
  const count = new Map<string, number>();
  for (const message of messages) {
    for (const id of [message.from, ...message.to]) count.set(id, (count.get(id) ?? 0) + 1);
  }
  const present = participants.filter(item => count.has(item.id));
  const room = Math.min(width * DRAWING_SHARE, width - FRAME_PX - TEXT_MIN_PX);
  const fit = Math.floor(room / COLUMN_PX.min);
  if (present.length === 0 || fit < Math.min(present.length, MIN_COLUMNS)) return null;
  const heaviest = [...present].sort((x, y) => count.get(y.id)! - count.get(x.id)!);
  const kept = new Set(
    (present.length <= fit ? present : heaviest.slice(0, fit - 1)).map(item => item.id)
  );
  const shown = present.filter(item => kept.has(item.id));
  const rest = present.filter(item => !kept.has(item.id));
  const slots = shown.length + (rest.length > 0 ? 1 : 0);
  const column = Math.round(Math.min(COLUMN_PX.max, Math.max(COLUMN_PX.min, room / slots)));
  const place = new Map(shown.map((item, index) => [item.id, index]));
  return {
    participants: shown,
    rest,
    column,
    width: slots * column,
    xOf: id => (place.get(id) ?? shown.length) * column + column / 2,
  };
}

export interface LadderStep {
  from: number;
  /** Ends of the arrows. Two readers in the shared column have one end. */
  to: readonly number[];
}

export function ladderStep(message: TalkMessage, columns: LadderColumns): LadderStep {
  const from = columns.xOf(message.from);
  return { from, to: [...new Set(message.to.map(columns.xOf))].filter(x => x !== from) };
}

export function involves(message: TalkMessage, id: string): boolean {
  return message.from === id || message.to.includes(id);
}
