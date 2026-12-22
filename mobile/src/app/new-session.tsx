import { useLocalSearchParams, useRouter } from "expo-router";

import type { SessionRef } from "@/data/sessions";
import { NewSessionSheet } from "@/features/sessions/new-session/new-session-sheet";
import { useNewSession } from "@/features/sessions/new-session/use-new-session";

/** M6. `computer` is the computer to select first. */
export default function NewSessionRoute() {
  const router = useRouter();
  const { computer } = useLocalSearchParams<{ computer?: string }>();
  const sheet = useNewSession({
    preferredComputerId: computer ?? null,
    // The session takes the place of the sheet, so "Back" returns to the list.
    onStarted: ({ computerId, workspaceId, sessionId }: SessionRef) =>
      router.replace({
        pathname: "/session",
        params: { computer: computerId, workspace: workspaceId, session: sessionId },
      }),
  });
  return (
    <NewSessionSheet
      {...sheet}
      onCancel={() => router.back()}
      onShowComputers={() => router.dismissTo("/computers")}
    />
  );
}
