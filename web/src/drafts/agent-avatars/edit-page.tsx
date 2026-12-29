/** The page of an agent that exists. A click on its face opens the chooser. */
import { useState, type MouseEvent } from "react";

import { AgentAppPage } from "../always-on-agents-shared/agent-page";
import { bodyForName } from "../agent-avatars-shared/bodies/library";
import type { BodyLook } from "../agent-avatars-shared/bodies/contract";
import { AvatarChooserDialog } from "../agent-avatars-shared/chooser/avatar-chooser";
import type { AgentLook } from "../agent-avatars-shared/contract";
import { PROFILES } from "../agent-profile/profile-fixtures";
import { ProfileHome } from "../agent-profile/profile-home";
import { AvatarBridge } from "./avatar-bridge";
import { CAST_IN_USE, CAST_LOOKS, appearanceOf } from "./cast";

const DATA = PROFILES["on-demand"];
const FACE = '[aria-label="Change picture"]';

export function EditPage() {
  const { agent } = DATA;
  const [look, setLook] = useState<AgentLook>(agent.appearance);
  const [body, setBody] = useState<BodyLook>({ body: bodyForName(agent.name).id });
  const [open, setOpen] = useState(true);
  /** The draft of the page opens its own popover from the face. This chooser takes its place. */
  const takeFace = (event: MouseEvent) => {
    if (!(event.target instanceof Element) || !event.target.closest(FACE)) return;
    event.stopPropagation();
    setOpen(true);
  };
  const shown = { ...agent, appearance: appearanceOf({ look, name: agent.name }) };
  return (
    <AvatarBridge looks={{ ...CAST_LOOKS, [agent.label]: look }}>
      <AgentAppPage agent={shown} width="max-w-6xl">
        <div className="contents" onClickCapture={takeFace}>
          <ProfileHome data={{ ...DATA, agent: shown }} />
        </div>
      </AgentAppPage>
      <AvatarChooserDialog
        body={body}
        inUse={CAST_IN_USE.filter(({ label }) => label !== agent.label)}
        label={agent.label}
        look={look}
        name={agent.name}
        onBody={setBody}
        onLook={setLook}
        onOpenChange={setOpen}
        open={open}
      />
    </AvatarBridge>
  );
}
