import { deferComponent } from "@/lib/defer-component";

/** The Later dialog. It has its own chunk because it brings the date picker and the note editor. */
export const DeferredSessionLaterDialog = deferComponent(() =>
  import("./session-later-dialog").then(module => module.SessionLaterDialog)
);
