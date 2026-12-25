import { useLocalSearchParams } from "expo-router";

import { SessionRenameSheet } from "@/features/sessions/list/session-rename-sheet";
import {
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { useSessionChange } from "@/features/sessions/list/use-session-change";
import { useSheetClose } from "@/features/shell/use-sheet-close";

/** "Rename session". `name` is the name now. */
export default function SessionRenameRoute() {
  const { close } = useSheetClose();
  const params = useLocalSearchParams<SessionRouteParams & { name?: string }>();
  const ref = sessionRefOf(params);
  const { busy, error, submit } = useSessionChange(ref);
  const rename = async (name: string) => {
    if (name === params.name || (await submit(api => api.rename(ref, name)))) close();
  };
  return (
    <SessionRenameSheet
      name={params.name ?? ""}
      busy={busy}
      error={error}
      onRename={name => void rename(name)}
    />
  );
}
