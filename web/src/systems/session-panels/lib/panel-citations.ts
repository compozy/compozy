import type { PanelItem } from "../types";

export function citationText(item: PanelItem) {
  return (
    item.text ??
    item.spans
      ?.map(span => {
        if (span.type === "mention" && span.name) return "@" + span.name;
        if (span.type === "cite" && span.ref) return "#" + span.ref;
        return span.text ?? "";
      })
      .join("")
  );
}
