import { createContext } from "react";

/** The props of the transcript component being rendered: tool `structured` data or agent args. */
export const ComponentPropsContext = createContext<Readonly<Record<string, unknown>> | null>(null);
