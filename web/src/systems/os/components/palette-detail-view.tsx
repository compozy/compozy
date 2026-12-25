import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Button, MetadataList } from "@compozy/ui";
import { deferComponent } from "@/lib/defer-component";

import type { CmdPaletteViewAction, CmdPaletteViewDetail } from "../lib/cmd-palette-types";
import { OsPaletteDetailSkeleton } from "./os-palette-skeletons";

const PaletteDetailMarkdown = deferComponent(() =>
  import("@compozy/ui/components/custom/markdown").then(module => module.Markdown)
);

export function PaletteDetailView({
  detail,
  onAction,
}: {
  detail: CmdPaletteViewDetail | null;
  onAction?: (action: CmdPaletteViewAction) => void;
}) {
  const locale = useLocale();
  if (detail === null) {
    return (
      <aside
        className="min-w-0 p-4 text-small-body text-muted-foreground"
        data-testid="palette-detail-empty"
      >
        {m.shell_select_an_item_to_inspect_it({}, { locale })}
      </aside>
    );
  }
  if (detail.is_loading) {
    return (
      <aside className="min-w-0 p-4" data-testid="palette-detail-loading">
        <OsPaletteDetailSkeleton label={m.shell_loading_details({}, { locale })} />
      </aside>
    );
  }
  return (
    <aside
      className="min-w-0 p-4 wrap-anywhere"
      data-testid="palette-detail-pane"
      aria-label={m.shell_item_details({}, { locale })}
    >
      {detail.markdown ? (
        <PaletteDetailMarkdown compact>{detail.markdown}</PaletteDetailMarkdown>
      ) : null}
      {detail.metadata && detail.metadata.length > 0 ? (
        <MetadataList className="not-first:mt-4">
          {detail.metadata.map(field => (
            <MetadataList.Row key={field.label} label={field.label}>
              {field.value}
            </MetadataList.Row>
          ))}
        </MetadataList>
      ) : null}
      {detail.actions && detail.actions.length > 0 ? (
        <div className="not-first:mt-4 flex flex-wrap gap-2">
          {detail.actions.map(action => (
            <Button
              key={rowActionKey(action)}
              className="h-auto min-h-control-compact max-w-full py-1 whitespace-normal wrap-anywhere"
              size="sm"
              variant={action.destructive ? "destructive" : "secondary"}
              onClick={() => onAction?.(action)}
            >
              {action.title}
            </Button>
          ))}
        </div>
      ) : null}
    </aside>
  );
}

function rowActionKey(action: CmdPaletteViewAction): string {
  const target = action.action;
  return [
    action.title,
    action.handler ?? "",
    action.submit_form ? "submit" : "",
    target?.kind ?? "",
    target?.tool ?? target?.op ?? target?.view ?? target?.app ?? target?.url ?? "",
  ].join(":");
}
