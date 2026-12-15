import { Button, MonoId } from "@compozy/ui";
import { Blocks, RotateCcw, TriangleAlert } from "@compozy/ui/icons";
import { Component, type ErrorInfo, type ReactNode } from "react";

/** An unknown block with no fallback the host can draw (US-032 AC-1). */
export function UnsupportedPanelBlock({
  blockType,
  extensionName,
}: {
  blockType: string;
  extensionName: string;
}) {
  return (
    <div
      className="flex items-start gap-3 wrap-anywhere rounded-md border border-dashed border-line-strong bg-sunken px-3.5 py-3"
      data-block-type={blockType}
      data-testid="panel-unsupported-block"
      role="status"
    >
      <Blocks aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="m-0 text-small-body font-medium text-fg">Block not supported</p>
        <p className="m-0 text-micro leading-relaxed text-muted-foreground">
          This version cannot show <MonoId value={blockType || "unknown"} /> from{" "}
          <span className="font-medium text-fg-2">{extensionName}</span>, and the extension sent no
          fallback.
        </p>
      </div>
    </div>
  );
}

interface PanelBlockBoundaryProps {
  blockType: string;
  children: ReactNode;
}

interface PanelBlockBoundaryState {
  error: Error | null;
}

/**
 * Isolates one block: a block that throws while it renders shows a quiet placeholder with Retry,
 * and the other blocks of the panel stay live (US-032 AC-2).
 */
export class PanelBlockBoundary extends Component<
  PanelBlockBoundaryProps,
  PanelBlockBoundaryState
> {
  state: PanelBlockBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): PanelBlockBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error(
      `Panel block "${this.props.blockType}" failed to render`,
      error,
      info.componentStack
    );
  }

  private retry = (): void => this.setState({ error: null });

  render(): ReactNode {
    const { error } = this.state;
    if (!error) return this.props.children;
    return (
      <div
        className="flex items-start gap-3 wrap-anywhere rounded-md border border-dashed border-line-strong bg-sunken px-3.5 py-3"
        data-block-type={this.props.blockType}
        data-testid="panel-invalid-block"
        role="alert"
      >
        <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-destructive" />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <p className="m-0 text-small-body font-medium text-fg">Could not display block</p>
          <p className="m-0 text-micro leading-relaxed text-muted-foreground">
            The extension sent data that <MonoId value={this.props.blockType || "unknown"} /> cannot
            show. Other blocks in this panel are not affected.
          </p>
        </div>
        <Button
          className="shrink-0"
          data-testid="panel-invalid-block-retry"
          onClick={this.retry}
          size="xs"
          type="button"
          variant="outline"
        >
          <RotateCcw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      </div>
    );
  }
}
