import * as m from "@compozy/i18n/messages/shell";
import { useEffect } from "react";
import { toast } from "@compozy/ui";

/**
 * Not-found posture on the desktop: the shell stays up (windows untouched);
 * the unknown path is reported once, non-blockingly.
 */
export function OsRouteNotFound() {
  useEffect(() => {
    toast.message(m.shell_page_not_found(), {
      description: m.shell_that_link_doesnt_open_anything(),
    });
  }, []);
  return null;
}
