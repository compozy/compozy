import { useStore } from "@xstate/store-react";
import type { ReactNode } from "react";

import { PanelBlockHostContext } from "../../contexts/panel-block-context";
import { useHistoryFocus } from "../../hooks/use-history-focus";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import {
  useMemberInspectorHost,
  type MemberInspectorSource,
} from "../../hooks/use-member-inspector-host";
import { memberInspectorLogic } from "../../stores/member-inspector-store";
import { MemberInspector } from "./member-inspector";

type HostProps = MemberInspectorSource & { children: ReactNode };

/** The same lead and backend view can follow a new Swarm. Retire the old selection and timers. */
export function MemberInspectorHost(props: HostProps) {
  const { scope, swarmId } = props;
  const scopeKey = JSON.stringify([scope.workspaceId, scope.profile, scope.sessionId]);
  const historyFocus = useHistoryFocus(scopeKey);
  return (
    <div
      className="relative isolate h-full min-h-0 min-w-0 overflow-hidden"
      key={JSON.stringify([scopeKey, swarmId])}
      ref={historyFocus}
    >
      <MemberInspectorScope {...props} />
    </div>
  );
}

function MemberInspectorScope(props: HostProps) {
  const host = usePanelBlockHost();
  const memberInspector = useStore(memberInspectorLogic);
  return (
    <PanelBlockHostContext value={{ ...host, swarmId: props.swarmId, memberInspector }}>
      <MemberInspectorFrame {...props} />
    </PanelBlockHostContext>
  );
}

/** The frame stays mounted at the same size, including its feed, drafts and replay controls. */
function MemberInspectorFrame({ children, ...source }: HostProps) {
  const { frame, local, detail, inspector } = useMemberInspectorHost(source);
  return (
    <>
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
    </>
  );
}
