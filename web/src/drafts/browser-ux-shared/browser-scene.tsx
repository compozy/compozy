/** The Browser as the only window: a session's Browser or the project's own. */
import { BrowserWindow, type BrowserWindowProps } from "./browser-window";
import { SESSION } from "./model";
import { Shell } from "./shell";

export interface BrowserSceneProps extends BrowserWindowProps {
  /** The Browser of the project; the Browser of the session when false. */
  project?: boolean;
  signIns?: number;
  session?: string;
}

export function BrowserScene({ project, signIns, session = SESSION, ...props }: BrowserSceneProps) {
  const { browser } = props;
  const signal = signIns ? "attention" : undefined;
  return (
    <Shell
      app="browser"
      activeTabId="browser"
      pageCount={browser.pages.length}
      signIns={signIns}
      tabs={[
        {
          id: "session",
          windows: [{ id: "win-session", app: "session", title: session, provider: "claude" }],
        },
        {
          id: "browser",
          windows: [
            {
              id: "win-browser",
              app: "browser",
              title: project ? "Browser" : `Browser · ${session}`,
              signal,
            },
          ],
        },
      ]}
    >
      <BrowserWindow {...props} />
    </Shell>
  );
}
