import { useState } from "react";

import { CodeHighlightPoolProvider } from "@compozy/ui";
import { createCodeHighlightWorker } from "@compozy/ui/lib/code-highlight-worker";

import { fileViewerTarget, type FileViewerTarget } from "../../lib/file-viewer-target";
import { FilesExplorer } from "../files-explorer";
import { ROOT } from "./files-story-helpers";

/** The explorer in a fixed frame, with the open file as its state. */
export function ExplorerStoryHarness({ initial }: { initial: FileViewerTarget | null }) {
  const [target, setTarget] = useState(initial);
  return (
    <CodeHighlightPoolProvider workerFactory={createCodeHighlightWorker}>
      <div className="flex h-[620px] w-full flex-col border border-line bg-canvas">
        <FilesExplorer
          root={ROOT}
          target={target}
          onOpenFile={(path, line, find) => setTarget(fileViewerTarget(path, line, find))}
        />
      </div>
    </CodeHighlightPoolProvider>
  );
}
