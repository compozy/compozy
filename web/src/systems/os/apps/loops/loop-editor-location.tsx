import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import { useCurrentWindowLiveDataEnabled } from "../../hooks/use-window-live-data-enabled";
import { LoopEditor } from "@/systems/loops";
import { useLoopWindowScope } from "./hooks/use-loop-window-scope";

export function LoopEditorLocation({ name }: { name: string }) {
  const locale = useLocale();
  const { workspaceId, search } = useLoopWindowScope();
  const liveDataEnabled = useCurrentWindowLiveDataEnabled();
  const navigate = useNavigate();
  const openLoops = () => void navigate({ to: "/loops" });
  const openLoop = () => void navigate({ to: "/loops/$name", params: { name }, search });
  return (
    <LoopEditor
      workspaceId={workspaceId}
      name={name}
      liveDataEnabled={liveDataEnabled}
      topbarIdentity={{
        onBack: openLoop,
        crumbs: [
          { id: "loops", label: m.shell_apps_loops({}, { locale }), onSelect: openLoops },
          { id: "loop", label: name, onSelect: openLoop },
        ],
        crumb: m.shell_apps_editor({}, { locale }),
      }}
      // Publish → continue to the run form for the freshly published definition.
      onPublished={loop =>
        void navigate({ to: "/loops/$name/run", params: { name: loop.name }, search })
      }
    />
  );
}
