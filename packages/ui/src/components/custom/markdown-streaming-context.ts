import { createContext } from "react";

/**
 * Whether the Markdown around a node is still arriving. Markdown inside it, such as the text of an
 * OpenUI card, inherits the value and closes an open mark only until the text is complete.
 */
export const MarkdownStreamingContext = createContext(false);
