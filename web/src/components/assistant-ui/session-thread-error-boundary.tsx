import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_chat";
import { Component, type ErrorInfo, type ReactNode } from "react";

import { Button, Eyebrow } from "@compozy/ui";

interface SessionThreadErrorBoundaryProps {
  children: ReactNode;
  onRetry?: () => void;
}

interface SessionThreadErrorBoundaryState {
  error: Error | null;
}

/**
 * Themed fallback for assistant-ui / timeline render failures. Matches
 * `ThreadError` visual language (danger Eyebrow + muted detail + outline retry).
 */
export class SessionThreadErrorBoundary extends Component<
  SessionThreadErrorBoundaryProps,
  SessionThreadErrorBoundaryState
> {
  state: SessionThreadErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): SessionThreadErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    if (typeof console !== "undefined" && typeof console.error === "function") {
      console.error("Session thread render failed", error, info.componentStack);
    }
  }

  private handleRetry = (): void => {
    this.setState({ error: null });
    this.props.onRetry?.();
  };

  render(): ReactNode {
    const { error } = this.state;
    if (error === null) {
      return this.props.children;
    }

    return <ThreadFailure error={error} onRetry={this.handleRetry} />;
  }
}

function ThreadFailure({ error, onRetry }: { error: Error; onRetry: () => void }) {
  const locale = useLocale();
  return (
    <div
      className="flex min-h-full w-full min-w-0 items-center justify-center py-12"
      role="alert"
      data-testid="session-thread-error-boundary"
    >
      <div className="max-w-md text-center">
        <Eyebrow className="text-destructive">
          {m.web_chat_thread_render_failed({}, { locale })}
        </Eyebrow>
        <p className="mt-2 text-small-body text-muted-foreground">
          {error.message.trim().length > 0
            ? error.message
            : m.web_chat_the_transcript_could_not_be_rendered({}, { locale })}
        </p>
        <Button
          type="button"
          variant="secondary"
          className="mt-4"
          onClick={onRetry}
          data-testid="session-thread-error-boundary-retry"
        >
          {m.web_chat_retry({}, { locale })}
        </Button>
      </div>
    </div>
  );
}
