import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import {
  Link,
  Outlet,
  useRouter,
  type ErrorComponentProps,
  type NotFoundRouteProps,
} from "@tanstack/react-router";
import { AlertTriangle, Compass, RefreshCw } from "@compozy/ui/icons";

import { Button, Empty, buttonVariants } from "@compozy/ui";

import { useReleaseActivationFocus } from "@/hooks/use-release-activation-focus";
import { isChunkLoadError } from "@/lib/chunk-reload-guard";
import { useAccountGateWatcher } from "@/systems/account";
import { HostedBrowserAccessBoundary } from "@/systems/computers";
import { FontAppearanceSync, TypeAppearanceSync } from "@/systems/theme";

function AccountGateWatcherHost() {
  useAccountGateWatcher();
  return null;
}

function RootAccessBoundary({ children }: { children: ReactNode }) {
  return <HostedBrowserAccessBoundary>{children}</HostedBrowserAccessBoundary>;
}

export function RootComponent() {
  useReleaseActivationFocus();
  return (
    <RootAccessBoundary>
      <div
        data-testid="root-shell"
        className="flex h-dvh flex-col overflow-hidden bg-background text-foreground"
      >
        <AccountGateWatcherHost />
        <FontAppearanceSync />
        <TypeAppearanceSync />
        <Outlet />
      </div>
    </RootAccessBoundary>
  );
}

const remoteHTTPAPIBlockedMessage =
  "remote HTTP API access is disabled unless the daemon is bound to a loopback host";

export function RootRouteErrorBoundary({ error }: ErrorComponentProps) {
  const locale = useLocale();

  const router = useRouter();
  // A part of the app that did not load stays failed until the page loads again.
  const needsReload = isChunkLoadError(error);
  const handleRetry = () => {
    if (needsReload) window.location.reload();
    else void router.invalidate();
  };

  return (
    <RootAccessBoundary>
      <RootBoundaryFrame testId="root-route-error">
        <Empty
          className="max-w-xl"
          cause={routeErrorCause(error, locale)}
          description={
            error instanceof Error && error.message === remoteHTTPAPIBlockedMessage
              ? m.web_routes_blocked_remote_http({}, { locale })
              : m.web_routes_this_screen_didnt_load_reload_to_try_again({}, { locale })
          }
          icon={AlertTriangle}
          title={m.web_routes_something_went_wrong({}, { locale })}
          titleAs="h1"
          action={
            <>
              <Button onClick={handleRetry} size="sm" type="button" variant="secondary">
                <RefreshCw className="size-3" />
                {needsReload
                  ? m.web_routes_reload({}, { locale })
                  : m.web_routes_retry({}, { locale })}
              </Button>
              <Link className={buttonVariants({ variant: "secondary", size: "sm" })} to="/">
                <Compass className="size-3" />
                {m.web_routes_go_home({}, { locale })}
              </Link>
            </>
          }
        />
      </RootBoundaryFrame>
    </RootAccessBoundary>
  );
}

export function RootRouteNotFoundBoundary({ routeId }: NotFoundRouteProps) {
  const locale = useLocale();

  return (
    <RootAccessBoundary>
      <RootBoundaryFrame routeId={routeId} testId="root-route-not-found">
        <Empty
          className="max-w-xl"
          description={m.web_routes_this_page_doesnt_exist({}, { locale })}
          icon={Compass}
          title={m.web_routes_page_not_found({}, { locale })}
          titleAs="h1"
          action={
            <Link className={buttonVariants({ variant: "secondary", size: "sm" })} to="/">
              <Compass className="size-3" />
              {m.web_routes_go_home({}, { locale })}
            </Link>
          }
        />
      </RootBoundaryFrame>
    </RootAccessBoundary>
  );
}

function RootBoundaryFrame({
  children,
  routeId,
  testId,
}: {
  children: ReactNode;
  routeId?: string;
  testId: string;
}) {
  return (
    <div className="flex min-h-dvh flex-col bg-background text-foreground">
      <main
        data-route-id={routeId}
        data-testid={testId}
        className="flex flex-1 items-center justify-center overflow-y-auto px-6 py-8"
      >
        {children}
      </main>
    </div>
  );
}

/** Safe detail for the collapsed disclosure; runtime messages may contain secrets. */
function routeErrorCause(error: unknown, locale: Locale = getLocale()): string | undefined {
  if (!(error instanceof Error)) return undefined;
  return m.web_routes_the_route_stopped_before_compozyos_could_render_this({}, { locale });
}
