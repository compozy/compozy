import * as m from "@compozy/i18n/messages/workspace";
import { toast } from "@compozy/ui";

/** Copies the absolute checkout path with one failure contract across workspace menus. */
export function copyWorktreePath(path: string): void {
  if (!navigator.clipboard || typeof navigator.clipboard.writeText !== "function") {
    toast.error(m.workspace_could_not_copy_the_path());
    return;
  }
  try {
    void navigator.clipboard.writeText(path).then(
      () => toast.success(m.workspace_path_copied()),
      () => toast.error(m.workspace_could_not_copy_the_path())
    );
  } catch {
    toast.error(m.workspace_could_not_copy_the_path());
  }
}
