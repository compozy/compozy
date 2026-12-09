import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@compozy/ui";

import type { PanelBlock } from "../../types";
import { PanelBlockHostContext, usePanelBlockHost } from "./panel-block-context";

export function PanelBlockDialog({ block, onClose }: { block: PanelBlock; onClose: () => void }) {
  const host = usePanelBlockHost();
  return (
    <Dialog
      onOpenChange={open => {
        if (!open) onClose();
      }}
      open
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{block.title}</DialogTitle>
        </DialogHeader>
        <PanelBlockHostContext
          value={{
            ...host,
            runAction: async (action, options) => {
              const saved = await host.runAction(action, options);
              if (saved && block.type === "form") onClose();
              return saved;
            },
          }}
        >
          {host.renderBlocks([block])}
        </PanelBlockHostContext>
      </DialogContent>
    </Dialog>
  );
}
