import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell";
import { Component, type ErrorInfo, type ReactNode } from "react";
import { AlertTriangle, RefreshCw } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

interface OsWindowErrorBoundaryProps {
  children: ReactNode;
  /** Window identity for the alert copy (the app title). */
  title: string;
  /** A shell feature can provide its own contained recovery surface. */
  fallback?: ReactNode;
}

interface OsWindowErrorBoundaryState {
  error: Error | null;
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
  state: OsWindowErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): OsWindowErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    if (typeof console !== "undefined" && typeof console.error === "function") {
      console.error("Window render failed", error, info.componentStack);
    }
  }

  private handleRetry = (): void => {
    this.setState({ error: null });
  };

  render(): ReactNode {
    const { error } = this.state;
    if (error === null) return this.props.children;
    if (this.props.fallback !== undefined) return this.props.fallback;

    return <WindowError title={this.props.title} onRetry={this.handleRetry} />;
  }
}

function WindowError({ title, onRetry }: { title: string; onRetry: () => void }) {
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
        description={m.shell_try_again_if_it_keeps_happening_close_and({}, { locale })}
        icon={AlertTriangle}
        title={m.shell_couldnt_open({ title }, { locale })}
        action={
          <Button onClick={onRetry} size="sm" type="button" variant="secondary">
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
            {m.shell_retry({}, { locale })}
          </Button>
        }
      />
    </div>
  );
}
