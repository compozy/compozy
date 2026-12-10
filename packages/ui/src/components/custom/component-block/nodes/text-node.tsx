import { CircleAlert, CircleCheck, Info, TriangleAlert } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { CALLOUT_TONE_CLASS, TEXT_TONE_CLASS } from "../block-utils";
import type { TextNode, TextTone } from "../types";

function resolveTextTone(tone: string | undefined): TextTone {
  return tone === "muted" || tone === "success" || tone === "warning" || tone === "danger"
    ? tone
    : "default";
}

function CalloutGlyph({ tone }: { tone: TextTone }) {
  if (tone === "success")
    return <CircleCheck aria-hidden="true" className="mt-0.5 size-4 shrink-0" />;
  if (tone === "warning")
    return <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />;
  if (tone === "danger")
    return <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />;
  return <Info aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-subtle" />;
}

/** `text`: body prose, or a one-line tinted notice when `variant` is `"callout"`. */
export function TextNodeView({ content, tone, weight, variant }: TextNode["props"]) {
  const resolved = resolveTextTone(tone);
  const weightClass = weight === "medium" ? "font-medium" : "font-normal";

  if (variant === "callout") {
    return (
      <div
        className={cn(
          "flex items-start gap-2.5 rounded-md px-3 py-2.5 text-small-body leading-5 shadow-hairline-inset",
          CALLOUT_TONE_CLASS[resolved],
          weightClass
        )}
        data-slot="component-block-callout"
        data-tone={resolved}
        role="note"
      >
        <CalloutGlyph tone={resolved} />
        <p className="m-0 min-w-0 flex-1 [overflow-wrap:anywhere]">{content}</p>
      </div>
    );
  }

  return (
    <p
      className={cn(
        "m-0 text-small-body leading-5 [overflow-wrap:anywhere]",
        TEXT_TONE_CLASS[resolved],
        weightClass
      )}
      data-slot="component-block-text"
    >
      {content}
    </p>
  );
}
