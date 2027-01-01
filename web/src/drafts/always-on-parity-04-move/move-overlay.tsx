/** The dialog that the move has open now. */
import { HERE } from "./computers";
import type { Move } from "./hooks/use-move";
import { useScrollToUnavailable } from "./hooks/use-scroll-to-unavailable";
import { MoveDialog } from "./move-dialog";
import { ElsewhereDialog, RestoreDialog, UnfinishedDialog } from "./restore-dialog";

/** The agent moved on to this computer before the first one asked for it again. */
const THIRD = "devbox";

export function MoveOverlay({ move, pickerOpen }: { move: Move; pickerOpen: boolean }) {
  const { overlay, place, target } = move;
  const close = () => move.setOverlay(null);
  useScrollToUnavailable(pickerOpen);
  switch (overlay) {
    case null:
      return null;
    case "restore":
      return (
        <RestoreDialog
          onClose={close}
          onRestore={() => {
            close();
            move.setPlace("here");
          }}
          other={place === "prepared" ? HERE.name : target}
          ownWork={place !== "prepared"}
        />
      );
    case "elsewhere":
      return <ElsewhereDialog onClose={close} other={target} place={THIRD} />;
    case "unfinished":
      return <UnfinishedDialog onClose={close} />;
    default:
      return (
        <MoveDialog
          onCancelMove={move.stop}
          onCheckAgain={() => move.setOverlay("plan")}
          onClose={close}
          onMove={move.start}
          onTarget={move.setTarget}
          phase={overlay}
          pickerOpen={pickerOpen}
          step={move.step}
          target={target}
        />
      );
  }
}
