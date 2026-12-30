import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { approvedMail, heldCommand, heldMail, heldTool } from "../mocks/held-actions";
import { companionUncertainFixture, uncertainMail } from "../mocks/companion-uncertain";
import { UncertainActionDock } from "./uncertain-action-row";
import { HeldActionDock } from "./held-action-dock";

export const meta = definePrototype({
  title: "Held actions",
  spec: "always-on-autonomy",
  surface: "S18",
  route: "/sessions/$id",
  states: [
    { id: "mail", label: "Edit the recipient or message" },
    { id: "command", label: "Terminal command" },
    { id: "tool", label: "No editable fields" },
    { id: "mail-narrow", label: "Email at 390 px" },
    { id: "command-narrow", label: "Command at 390 px" },
    { id: "tool-narrow", label: "No editable fields at 390 px" },
    { id: "elsewhere", label: "Edited on another device" },
    { id: "done", label: "Receipt" },
    { id: "uncertain", label: "Unknown result" },
    { id: "uncertain-narrow", label: "Unknown result at 390 px" },
  ],
});

export default function HeldActionsPrototype({ state }: PrototypeProps) {
  const [example, width] = state.split("-");
  const approval =
    example === "command"
      ? heldCommand
      : example === "tool"
        ? heldTool
        : state === "done" || state === "elsewhere"
          ? approvedMail
          : heldMail;
  return (
    <PageContent
      density="compact"
      className={width === "narrow" ? "mx-auto max-w-[390px] px-0" : "mx-auto max-w-[720px] px-0"}
    >
      {example === "uncertain" ? (
        <UncertainActionDock item={uncertainMail} model={companionUncertainFixture} />
      ) : (
        <HeldActionDock
          approval={approval}
          isSubmitting={false}
          decidedElsewhere={state === "elsewhere"}
          decide={() => undefined}
        />
      )}
    </PageContent>
  );
}
