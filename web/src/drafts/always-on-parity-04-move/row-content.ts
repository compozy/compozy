/** What the row above the message field says for each place. */
import { HERE } from "./computers";
import type { MoveCopy } from "./copy";
import type { Place } from "./move-scenes";

export interface MoveRowContent {
  title: string;
  line?: string;
  action: string;
  onAction: () => void;
  busy?: boolean;
  attention?: boolean;
}

/** One sentence and one action for each place, in the row above the message field. */
export function rowOf(
  place: Place,
  t: MoveCopy,
  target: string,
  asking: boolean,
  on: { show: () => void; open: () => void; ask: () => void; restore: () => void }
): MoveRowContent | null {
  switch (place) {
    case "moving":
      return { title: t.movingRow(target), action: t.show, onAction: on.show, busy: true };
    case "moved":
      return { title: t.moved(target), line: t.movedLine, action: t.openThere, onAction: on.open };
    case "no-answer":
      return {
        title: t.stopped,
        line: t.noAnswer(target),
        action: asking ? t.asking : t.tryAgain,
        onAction: on.ask,
        busy: asking,
        attention: !asking,
      };
    case "lost":
      return {
        title: t.moved(target),
        line: t.lostLine(target),
        action: t.restore,
        onAction: on.restore,
      };
    case "prepared":
      return {
        title: t.prepared,
        line: t.preparedLine(HERE.name),
        action: t.restore,
        onAction: on.restore,
        attention: true,
      };
    default:
      return null;
  }
}
