/** The form of the limits in the dialog of the panel. */
import { useState } from "react";

import { PanelBlockDialog } from "../../components/blocks/panel-block-dialog";
import type { TeamRun } from "../../lib/team-run/types";
import { limitsForm } from "./limits";

export interface LimitsDialogProps {
  run: TeamRun;
  /** The number of members in the field. It is the limit of the run by default. */
  members?: number;
}

export function LimitsDialog({ run, members }: LimitsDialogProps) {
  const [open, setOpen] = useState(true);
  if (!open) return null;
  const block = limitsForm(run, members ?? run.memberLimit);
  return <PanelBlockDialog block={block} onClose={() => setOpen(false)} />;
}
