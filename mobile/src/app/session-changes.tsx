import { useLocalSearchParams } from "expo-router";

import { SessionChanges } from "@/features/sessions/transcript/changes/session-changes";
import {
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";

/** The changed files of one session and their diffs. They stay in memory only. */
export default function SessionChangesRoute() {
  return <SessionChanges session={sessionRefOf(useLocalSearchParams<SessionRouteParams>())} />;
}
