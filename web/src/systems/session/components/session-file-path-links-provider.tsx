import type { ReactNode } from "react";

import { useFilePathLinks } from "../hooks/use-file-path-links";
import { FilePathLinksContext, FilePathLinksProvidedContext } from "../lib/file-path-links-context";

/** Reads one session's path actions once, for every message and changed-file row below it. */
export function SessionFilePathLinksProvider({ children }: { children: ReactNode }) {
  const links = useFilePathLinks();
  return (
    <FilePathLinksProvidedContext value={true}>
      <FilePathLinksContext value={links}>{children}</FilePathLinksContext>
    </FilePathLinksProvidedContext>
  );
}
