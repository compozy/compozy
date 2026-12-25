import { useLocalSearchParams } from "expo-router";

import { RuntimeSheet } from "@/features/sessions/composer/runtime-sheet";
import { useRuntimeSheet } from "@/features/sessions/composer/use-runtime-sheet";
import { useSheetClose } from "@/features/shell/use-sheet-close";

interface RuntimeParams extends Record<string, string | undefined> {
  computer: string;
  workspace: string;
  session: string;
}

/** The runtime sheet over an open session. The parameters are the parts of a `SessionRef`. */
export default function SessionRuntimeRoute() {
  const { close } = useSheetClose();
  const { computer, workspace, session } = useLocalSearchParams<RuntimeParams>();
  const sheet = useRuntimeSheet(
    { computerId: computer, workspaceId: workspace, sessionId: session },
    close
  );
  return <RuntimeSheet {...sheet} />;
}
