import { useLocalSearchParams, useRouter } from "expo-router";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";
import { sessionParams } from "@/features/sessions/list/session-sheet-routes";
import { offerStartedSession, reportFailedStart } from "@/features/sessions/new-session/late-start";
import { NewSessionSheet } from "@/features/sessions/new-session/new-session-sheet";
import type { NewSessionError } from "@/features/sessions/new-session/start-session";
import { useNewSession } from "@/features/sessions/new-session/use-new-session";
import { useSheetClose } from "@/features/shell/use-sheet-close";

/** M6. `computer` is the computer to select first. */
export default function NewSessionRoute() {
  const router = useRouter();
  const { sessions } = useDataSource();
  const { isOpen, leave, close } = useSheetClose();
  const { computer } = useLocalSearchParams<{ computer?: string }>();
  const sheet = useNewSession({
    preferredComputerId: computer ?? null,
    onStarted: (ref: SessionRef) => {
      const session = {
        pathname: "/session",
        params: { ...sessionParams(ref), focus: "composer" },
      } as const;
      // The session takes the place of the sheet, so "Back" returns to the list.
      if (leave(() => router.replace(session))) return;
      offerStartedSession(sessions, ref, () => router.push(session));
    },
    // The open sheet shows the error by itself.
    onFailed: (error: NewSessionError) => {
      if (!isOpen()) reportFailedStart(error);
    },
  });
  return (
    <NewSessionSheet
      {...sheet}
      onCancel={close}
      onShowComputers={() => router.dismissTo("/computers")}
    />
  );
}
