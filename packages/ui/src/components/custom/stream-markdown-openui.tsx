import * as React from "react";
import { Block, type BlockProps } from "streamdown";

import { fenceIndexOf, placedFenceIndex } from "./component-block/openui/fences";
import { OpenUIFence } from "./component-block/openui-fence";
import {
  StreamMarkdownBlockIndexContext,
  type StreamMarkdownOpenUI,
} from "./stream-markdown-openui-context";

/** Streamdown's own block, inside the block index its `openui` fences read. */
export function StreamMarkdownOpenUIBlock(props: BlockProps) {
  return (
    <StreamMarkdownBlockIndexContext value={props.index}>
      <Block {...props} />
    </StreamMarkdownBlockIndexContext>
  );
}

/**
 * The fence index of a placement in this document. The block split and the placement's
 * block-relative line give each placement its own reading-order index, also when two fences have
 * the same code. Without the split it matches the code alone.
 */
function documentFenceIndex(
  openUI: StreamMarkdownOpenUI,
  code: string,
  blockIndex: number | null,
  line: number | undefined
): number {
  const split = openUI.blocks.current;
  const blockFences = blockIndex === null ? undefined : split?.fences[blockIndex];
  if (!split || blockIndex === null || !blockFences) return fenceIndexOf(openUI.fences, code);
  return (split.starts[blockIndex] ?? 0) + placedFenceIndex(blockFences, code, line);
}

/**
 * An `openui` fence inside `StreamMarkdown`. Its index counts the `openui` fences of earlier
 * text parts (`fenceIndexOffset`) and of this document. A closed fence is final even while the
 * message still streams.
 */
export function StreamMarkdownOpenUIFence({
  code,
  line,
  openUI,
  streaming,
}: {
  code: string;
  /** The zero-based line of the opening marker in the fence's Streamdown block. */
  line: number | undefined;
  openUI: StreamMarkdownOpenUI;
  streaming: boolean;
}) {
  const blockIndex = React.use(StreamMarkdownBlockIndexContext);
  const local = documentFenceIndex(openUI, code, blockIndex, line);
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
