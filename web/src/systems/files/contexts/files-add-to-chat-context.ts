import { createContext } from "react";

import type { FileReference } from "../lib/file-reference";

export type FilesAddToChat = (reference: FileReference) => void;

/**
 * Add to chat for every surface of one Files window: the file menu and the viewer's selection. The
 * desktop shell owns the choice of the session, so it is null outside a Files window and the
 * verb is absent there.
 */
export const FilesAddToChatContext = createContext<FilesAddToChat | null>(null);
