import * as settings from "@compozy/i18n/messages/mobile_settings";
import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { useCanGoBack, useRouter, useSegments, type ErrorBoundaryProps } from "expo-router";
import CircleAlert from "lucide-react-native/icons/circle-alert";
import { useEffect, type ReactNode } from "react";
import { View } from "react-native";

import { Button, EmptyState } from "@/components/ui";
import { useDataSource } from "@/data/data-source-context";
import type { KeyValueStore } from "@/data/key-value-store";
import { copyDiagnostics } from "@/features/diagnostics/copy-diagnostics";
import { recordError } from "@/features/diagnostics/last-error";

interface FailureProps extends ErrorBoundaryProps {
  /** What failed, for the diagnostics. */
  part: string;
  storage: KeyValueStore;
  /** The second way out, below "Try again". */
  children?: ReactNode;
}

function Failure({ error, retry, part, storage, children }: FailureProps) {
  const locale = useLocale();

  useEffect(() => {
    recordError(storage, part, error);
  }, [storage, part, error]);

  return (
    <View className="flex-1 bg-background">
      <EmptyState
        className="flex-1"
        icon={CircleAlert}
        title={m.mobile_shell_something_went_wrong({}, { locale })}
        actions={
          <>
            <Button label={m.mobile_shell_try_again({}, { locale })} onPress={() => void retry()} />
            {children}
          </>
        }
      />
    </View>
  );
}

/** Takes the place of a screen that cannot draw. The tabs and the screens below it stay. */
export function ScreenError(props: ErrorBoundaryProps) {
  const locale = useLocale();
  const router = useRouter();
  const { storage } = useDataSource();
  const canGoBack = useCanGoBack();
  // A notification can open the session with no screen below it.
  const onSession = useSegments()[0] === "session";
  return (
    <Failure {...props} part="screen" storage={storage}>
      {(canGoBack || onSession) && (
        <Button
          label={m.mobile_shell_back({}, { locale })}
          variant="secondary"
          onPress={() => (router.canGoBack() ? router.back() : router.dismissTo("/sessions"))}
        />
      )}
    </Failure>
  );
}

/**
 * Takes the place of the whole app, above every provider and every screen. Settings are out of reach
 * here, so this screen also copies the diagnostics.
 */
export function AppError({ storage, ...props }: ErrorBoundaryProps & { storage: KeyValueStore }) {
  const locale = useLocale();
  return (
    <Failure {...props} part="app" storage={storage}>
      <Button
        label={settings.mobile_settings_copy_diagnostics({}, { locale })}
        variant="secondary"
        onPress={() => void copyDiagnostics(storage)}
      />
    </Failure>
  );
}
