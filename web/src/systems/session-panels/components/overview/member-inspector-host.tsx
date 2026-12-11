import type { ReactNode } from "react";

import { PanelBlockHostContext } from "../../contexts/panel-block-context";
import {
  useMemberInspectorHost,
  type MemberInspectorSource,
} from "../../hooks/use-member-inspector-host";
import { MemberInspector } from "./member-inspector";

/** The frame stays mounted at the same size, including its feed, drafts and replay controls. */
export function MemberInspectorHost({
  children,
  ...source
}: MemberInspectorSource & { children: ReactNode }) {
  const { frame, local, detail, inspector } = useMemberInspectorHost(source);
  return (
    <div className="relative isolate h-full min-h-0 min-w-0 overflow-hidden">
      <PanelBlockHostContext value={local}>
        <div className="relative z-0 h-full min-h-0 min-w-0" inert={Boolean(inspector)} ref={frame}>
          {children}
        </div>
      </PanelBlockHostContext>
      {inspector ? (
        <PanelBlockHostContext value={detail}>
          <MemberInspector {...inspector} />
        </PanelBlockHostContext>
      ) : null}
    </div>
  );
}
