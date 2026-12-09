import { fenceIndexOf } from "./component-block/openui/fences";
import { OpenUIFence } from "./component-block/openui-fence";
import type { StreamMarkdownOpenUI } from "./stream-markdown-openui-context";

/**
 * An `openui` fence inside `StreamMarkdown`. Its index counts the `openui` fences of earlier
 * text parts (`fenceIndexOffset`) and of this document. A closed fence is final even while the
 * message still streams.
 */
export function StreamMarkdownOpenUIFence({
  code,
  openUI,
  streaming,
}: {
  code: string;
  openUI: StreamMarkdownOpenUI;
  streaming: boolean;
}) {
  const local = fenceIndexOf(openUI.fences, code);
  const closed = openUI.fences[local]?.closed ?? false;
  return (
    <OpenUIFence
      className="my-5"
      code={code}
      complete={!streaming || closed}
      fenceIndex={(openUI.host.fenceIndexOffset ?? 0) + local}
      host={openUI.host}
    />
  );
}
