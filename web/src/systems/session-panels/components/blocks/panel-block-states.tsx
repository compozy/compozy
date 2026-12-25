import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

  return (
    <div
      className="flex items-start gap-3 wrap-anywhere rounded-md border border-dashed border-line-strong bg-sunken px-3.5 py-3"
      data-block-type={blockType}
      data-testid="panel-unsupported-block"
      role="status"
    >
      <Blocks aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="m-0 text-small-body font-medium text-fg">
          {m.panels_block_not_supported({}, { locale })}
        </p>
        <p className="m-0 text-micro leading-relaxed text-muted-foreground">
          {m.panels_this_version_cannot_show({}, { locale })}{" "}
          <MonoId value={blockType || "unknown"} /> {m.panels_from_2({}, { locale })}{" "}
          <span className="font-medium text-fg-2">{extensionName}</span>
          {m.panels_and_the_extension_sent_no_fallback({}, { locale })}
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
    return <FailedPanelBlock blockType={this.props.blockType} retry={this.retry} />;
  }
}
function FailedPanelBlock({ blockType, retry }: { blockType: string; retry: () => void }) {
  const locale = useLocale();
  return (
    <div
      className="flex items-start gap-3 wrap-anywhere rounded-md border border-dashed border-line-strong bg-sunken px-3.5 py-3"
      data-block-type={blockType}
      data-testid="panel-invalid-block"
      role="alert"
    >
      <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-destructive" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="m-0 text-small-body font-medium text-fg">
          {m.panels_could_not_display_block({}, { locale })}
        </p>
        <p className="m-0 text-micro leading-relaxed text-muted-foreground">
          {m.panels_the_extension_sent_data_that({}, { locale })}{" "}
          <MonoId value={blockType || "unknown"} />{" "}
          {m.panels_cannot_show_other_blocks_in_this_panel_are({}, { locale })}
        </p>
      </div>
      <Button
        className="shrink-0"
        data-testid="panel-invalid-block-retry"
        onClick={retry}
        size="xs"
        type="button"
        variant="outline"
      >
        <RotateCcw aria-hidden="true" className="size-3" />
        {m.panels_retry({}, { locale })}
      </Button>
    </div>
  );
}
