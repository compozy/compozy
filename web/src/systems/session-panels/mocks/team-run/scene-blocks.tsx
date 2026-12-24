/**
 * The blocks that a scene draws: a form and its actions. The registry of the panel also has blocks
 * that read from the daemon, and the prototypes cannot import those.
 */
import { ActionBlock } from "../../components/blocks/action-blocks";
import { FormBlockView } from "../../components/blocks/form-block-view";
import type { PanelBlock } from "../../types";

/** No form of a scene has a field of the type `runtime`. `ModelForm` draws the model of a member. */
const NoRuntimeField = () => null;

export function SceneBlocks({ blocks = [] }: { blocks?: readonly PanelBlock[] }) {
  return blocks.map(block => {
    if (block.type === "form")
      return <FormBlockView block={block} key={block.id} runtimeField={NoRuntimeField} />;
    if (block.type === "action") return <ActionBlock block={block} key={block.action?.id} />;
    throw new Error(`A scene has no renderer for the block type ${block.type}.`);
  });
}
