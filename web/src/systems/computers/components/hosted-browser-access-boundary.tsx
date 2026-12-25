import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { lazy, Suspense, useEffect, type ReactNode } from "react";
import { Button, Empty, Spinner } from "@compozy/ui";
import { AlertTriangle, RefreshCw } from "@compozy/ui/icons";

import { isHostedOriginCandidate } from "@/lib/hosted-browser-auth";

import { HostedBrowserContext } from "../contexts/hosted-browser-context";
import {
  useHostedBrowserAccess,
  type UseHostedBrowserAccessOptions,
} from "../hooks/use-hosted-browser-access";
import { useIsWideBrowser } from "../hooks/use-is-wide-browser";
import { BrowserSignInGate } from "./browser-sign-in-gate";

const loadHostedPhoneApp = () =>
  import("./hosted-phone-app").then(module => ({ default: module.HostedPhoneApp }));
// The root route error screen also mounts this boundary. Keep import recovery
// outside the phone chunk and reload the document to clear React.lazy's cache.
const HostedPhoneApp = lazy(() => loadHostedPhoneApp().catch(() => ({ default: PhoneLoadError })));

function PhoneLoadError() {
  const locale = useLocale();

  return (
    <main className="flex min-h-dvh items-center justify-center bg-background px-6 py-8 text-foreground">
      <Empty
        className="max-w-xl"
        description={m.computers_this_screen_didnt_load_reload_to_try_again({}, { locale })}
        icon={AlertTriangle}
        title={m.computers_something_went_wrong({}, { locale })}
        titleAs="h1"
        action={
          <Button
            onClick={() => window.location.reload()}
            size="sm"
            type="button"
            variant="secondary"
          >
            <RefreshCw className="size-3" />
            {m.computers_retry({}, { locale })}
          </Button>
        }
      />
    </main>
  );
}

export interface HostedBrowserAccessBoundaryProps {
  children: ReactNode;
  /** Test seam for navigation / approval polling options. */
  accessOptions?: Omit<UseHostedBrowserAccessOptions, "enabled">;
}

function HostedBrowserAccessActive({ children, accessOptions }: HostedBrowserAccessBoundaryProps) {
  const locale = useLocale();

  const access = useHostedBrowserAccess({ enabled: true, ...accessOptions });
  const isWide = useIsWideBrowser();

  // Start the phone shell alongside the hosted access check. Local and wide
  // browsers can boot without importing the phone chat and terminal.
  useEffect(() => {
    if (!isWide && access.state.kind === "checking") {
      void Promise.allSettled([loadHostedPhoneApp()]);
    }
  }, [access.state.kind, isWide]);

  const connecting = (
    <div
      className="flex min-h-dvh items-center justify-center bg-background text-muted-foreground"
      data-testid="hosted-browser-checking"
    >
      <div className="flex items-center gap-2 text-small-body">
        <Spinner aria-hidden="true" className="size-4" />
        <span>
          {m.computers_connecting_to({}, { locale })}
          {access.computerName}…
        </span>
      </div>
    </div>
  );

  if (access.state.kind === "checking") return connecting;

  if (access.state.kind !== "ready") {
    return (
      <BrowserSignInGate
        browserFingerprint={
          access.state.kind === "waiting_approval" ? access.browserFingerprint : undefined
        }
        computerName={access.computerName}
        deviceName={access.deviceName}
        errorMessage={access.state.kind === "sign_in" ? access.state.errorMessage : undefined}
        graceDaysLeft={access.state.kind === "needs_pro" ? access.state.graceDaysLeft : undefined}
        hostname={access.hostname}
        kind={access.state.kind}
        onPrimaryAction={access.primaryGateAction}
        onSecondaryAction={access.secondaryGateAction}
        onSignInProvider={access.signInWithProvider}
        signedInEmail={
          access.state.kind === "another_account" ? access.state.signedInEmail : undefined
        }
      />
    );
  }

  if (!access.contextValue) return connecting;

  return (
    <HostedBrowserContext value={access.contextValue}>
      {isWide ? (
        children
      ) : (
        <Suspense fallback={connecting}>
          <HostedPhoneApp />
        </Suspense>
      )}
    </HostedBrowserContext>
  );
}

/**
 * Root access boundary for hosted computer origins (`https://<slug>.compozy.run`, U8).
 *
 * On hosted origins, owns the Sign in to CompozyOS gate (WebCrypto P-256 + PKCE + DPoP),
 * renders the desktop web shell at wide widths (`>= 1024 px`), and switches to the
 * compact phone layout below `1024 px`. On other origins it renders its children.
 */
export function HostedBrowserAccessBoundary({
  children,
  accessOptions,
}: HostedBrowserAccessBoundaryProps) {
  if (!isHostedOriginCandidate()) {
    return <>{children}</>;
  }
  return (
    <HostedBrowserAccessActive accessOptions={accessOptions}>{children}</HostedBrowserAccessActive>
  );
}
