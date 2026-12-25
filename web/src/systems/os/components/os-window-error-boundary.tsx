import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell";
import { Component, type ErrorInfo, type ReactNode } from "react";
import { AlertTriangle, RefreshCw } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

import { isChunkLoadError } from "@/lib/chunk-reload-guard";

interface OsWindowErrorBoundaryProps {
  children: ReactNode;
  /** Window identity for the alert copy (the app title). */
  title: string;
  /** False while a host keeps closed content mounted. The next open forgets the failure. */
  open?: boolean;
  /** A shell feature can provide its own contained recovery surface. */
  fallback?: ReactNode;
}

interface OsWindowErrorBoundaryState {
  error: Error | null;
  open: boolean;
}

/**
 * Per-window render failure isolation (rewrite of the route-level
 * `AppRouteErrorBoundary`): one window crashing never takes down the desktop
 * or its sibling windows. Class component per React's error-boundary contract.
 */
export class OsWindowErrorBoundary extends Component<
  OsWindowErrorBoundaryProps,
  OsWindowErrorBoundaryState
> {
  state: OsWindowErrorBoundaryState = { error: null, open: true };

  static getDerivedStateFromError(error: Error): Partial<OsWindowErrorBoundaryState> {
    return { error };
  }

  static getDerivedStateFromProps(
    { open = true }: OsWindowErrorBoundaryProps,
    state: OsWindowErrorBoundaryState
  ): Partial<OsWindowErrorBoundaryState> | null {
    if (open === state.open) return null;
    return open ? { open, error: null } : { open };
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    if (typeof console !== "undefined" && typeof console.error === "function") {
      console.error("Window render failed", error, info.componentStack);
    }
  }

  private retry = (): void => {
    this.setState({ error: null });
  };

  render(): ReactNode {
    const { error } = this.state;
    if (error === null) return this.props.children;
    if (this.props.fallback !== undefined) return this.props.fallback;

    return (
      <WindowError
        title={this.props.title}
        needsReload={isChunkLoadError(error)}
        onRetry={this.retry}
      />
    );
  }
}

function WindowError({
  title,
  needsReload,
  onRetry,
}: {
  title: string;
  /** The window's code did not load, and rendering again cannot load it. */
  needsReload: boolean;
  onRetry: () => void;
}) {
  const locale = useLocale();
  return (
    <div
      className="flex min-h-full w-full items-center justify-center p-6"
      role="alert"
      data-testid="os-window-error"
    >
      <Empty
        className="max-w-md"
        // Raw render errors may carry secrets or internals; the console keeps them.
        cause={m.shell_the_window_stopped_before_compozy_os_could_show({}, { locale })}
        description={
          needsReload
            ? m.shell_reload_compozy_os_to_try_again({}, { locale })
            : m.shell_try_again_if_it_keeps_happening_close_and({}, { locale })
        }
        icon={AlertTriangle}
        title={m.shell_couldnt_open({ title }, { locale })}
        action={
          <Button
            onClick={needsReload ? () => window.location.reload() : onRetry}
            size="sm"
            type="button"
            variant="secondary"
          >
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
            {needsReload ? m.shell_reload({}, { locale }) : m.shell_retry({}, { locale })}
          </Button>
        }
      />
    </div>
  );
}
