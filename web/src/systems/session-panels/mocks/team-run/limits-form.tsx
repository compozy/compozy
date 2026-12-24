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

export function LimitsDialog({ run, members = run.memberLimit }: LimitsDialogProps) {
  const [open, setOpen] = useState(true);
  if (!open) return null;
  return <PanelBlockDialog block={limitsForm(run, members)} onClose={() => setOpen(false)} />;
}
