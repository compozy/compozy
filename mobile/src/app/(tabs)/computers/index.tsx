import { getLocale } from "@compozy/i18n";
import { useRouter } from "expo-router";
import { Share } from "react-native";

import { useSession } from "@/features/auth/session-context";
import { PROVIDER_LABEL } from "@/features/auth/sign-in-state";
import { ComputersList } from "@/features/computers/computers-list";
import { setupMessage } from "@/features/computers/phone-access";
import { useComputerActivity } from "@/features/computers/use-computer-activity";
import { useComputers } from "@/features/computers/use-computers";

export default function ComputersRoute() {
  const router = useRouter();
  const { state: session } = useSession();
  const { state, refreshing, retryingId, refresh, retry } = useComputers();
  const activity = useComputerActivity();
  if (session.status !== "signed_in") return null;
  const { email, provider } = session.session;
  return (
    <ComputersList
      state={state}
      activity={activity}
      refreshing={refreshing}
      retryingId={retryingId}
      account={{ email, provider }}
      onShareSetup={() => {
        // A closed or failed share sheet needs no message: the steps stay on the screen.
        void Share.share({
          message: setupMessage(provider && PROVIDER_LABEL[provider], getLocale()),
        }).catch(() => undefined);
      }}
      onRefresh={() => void refresh()}
      // US-009.AC-2: slice s5 reads `computer` and filters the session list.
      onOpen={computer => router.navigate({ pathname: "/sessions", params: { computer } })}
      onRetry={computerId => void retry(computerId)}
    />
  );
}
