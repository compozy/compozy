import { PropertyRow } from "@compozy/ui";

import type { SessionPlacementView } from "../lib/session-placement";

/** The reason of an Auto choice in the inspector. */
export function SessionInspectorPlacement({ placement }: { placement: SessionPlacementView }) {
  return (
    <PropertyRow
      className="items-start"
      data-testid="inspector-placement"
      editor={
        <span className="flex min-w-0 flex-col items-end gap-0.5 text-end">
          <span className="text-form-input font-medium wrap-anywhere text-fg">
            {placement.reason}
          </span>
          {placement.details ? (
            <span
              className="text-eyebrow wrap-anywhere text-muted-foreground"
              data-testid="inspector-placement-details"
              title={placement.detailsTitle}
            >
              {placement.details}
            </span>
          ) : null}
        </span>
      }
      label={placement.label}
    />
  );
}
