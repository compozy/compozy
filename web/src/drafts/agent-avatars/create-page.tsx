/** The page that makes an agent. The chooser opens from its face. */
import { Bot, Pencil } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Dialog,
  DialogContent,
  EntityDialogFooter,
  EntityDialogHeader,
  Eyebrow,
  Input,
  cn,
  dialogShellClass,
} from "@compozy/ui";
import { protoHref } from "@protohq/cli";

import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { BodyFigure } from "../agent-avatars-shared/bodies/figure";
import { bodyOf } from "../agent-avatars-shared/bodies/library";
import type { BodyLook } from "../agent-avatars-shared/bodies/contract";
import {
  AvatarChooserDialog,
  type ChooserPart,
} from "../agent-avatars-shared/chooser/avatar-chooser";
import { randomBody, randomLook } from "../agent-avatars-shared/chooser/model";
import type { AgentLook } from "../agent-avatars-shared/contract";
import { AgentPreview } from "../agent-create/agent-preview";
import { Advanced, Instructions } from "../agent-create/details";
import { EMPTY_DRAFT, TEMPLATES, shortNameFor, type Draft } from "../agent-create/model";
import { RunSettings } from "../agent-create/run-settings";
import { AgentsPage } from "../always-on-agents-shared/agents-page";
import { goToState } from "../always-on-agents-shared/go-to-state";
import { AvatarBridge } from "./avatar-bridge";
import { CAST_IN_USE, CAST_LOOKS, LISTED, appearanceOf } from "./cast";

const FIGURE = { wide: 128, phone: 100 };
/** The first figure of a new agent shows that a body is more than a suit. */
const NOT_FIRST = ["outfits/astronaut"] as const;
const FIELD =
  "-ml-2.5 h-auto w-[calc(100%+0.625rem)] border-transparent bg-transparent px-2.5 shadow-none hover:bg-hover focus-visible:border-transparent focus-visible:bg-hover focus-visible:shadow-none";

/** The head and the body of the new agent. They open the chooser. */
export function FigureButton({
  look,
  body,
  onOpen,
}: {
  look: AgentLook;
  body: BodyLook;
  onOpen: () => void;
}) {
  const phone = useMediaQuery("(max-width: 760px)");
  return (
    <button
      aria-label="Change avatar"
      className="group/face relative grid size-32 shrink-0 cursor-pointer place-items-center rounded-lg outline-none transition-colors hover:bg-hover focus-visible:shadow-focus-ring max-[760px]:-ml-2 max-[760px]:size-25"
      onClick={onOpen}
      type="button"
    >
      <BodyFigure
        body={bodyOf(body.body)}
        color={body.color}
        look={look}
        pose="wait"
        size={phone ? FIGURE.phone : FIGURE.wide}
        still
      />
      <span
        aria-hidden="true"
        className="absolute right-1 bottom-1 grid size-7 place-items-center rounded-full bg-elevated text-muted-foreground shadow-card"
      >
        <Pencil className="size-3.5" />
      </span>
    </button>
  );
}

export interface CreatePageProps {
  /** Without it, the agent starts with a random head that no other agent has. */
  initialLook?: AgentLook;
  initial?: Partial<Draft>;
  initialOpen: boolean;
  part?: ChooserPart;
}

const close = () => goToState("everywhere");

export function CreatePage({ initialLook, initial, initialOpen, part }: CreatePageProps) {
  const [draft, setDraft] = useState<Draft>({
    ...EMPTY_DRAFT,
    instructions: TEMPLATES[1]!.body,
    ...initial,
  });
  const [look, setLook] = useState<AgentLook>(() => initialLook ?? randomLook(null, CAST_IN_USE));
  const [body, setBody] = useState<BodyLook>(() => randomBody(NOT_FIRST));
  const [open, setOpen] = useState(initialOpen);
  const patch = (next: Partial<Draft>) => setDraft(current => ({ ...current, ...next }));
  const label = draft.name.trim();
  const slug = shortNameFor(label) || "new-agent";
  const shown: Draft = { ...draft, appearance: appearanceOf({ look, name: slug }) };
  return (
    <AvatarBridge looks={{ ...CAST_LOOKS, [label || "Your agent"]: look }}>
      <AgentsPage
        alwaysOn={LISTED.alwaysOn}
        onDemand={LISTED.onDemand}
        overlay={
          <Dialog onOpenChange={next => (next ? undefined : close())} open>
            <DialogContent
              className={cn(
                "grid-rows-[auto_minmax(0,1fr)_auto] text-fg",
                dialogShellClass("xl", { fill: true })
              )}
              showCloseButton={false}
              unframed
            >
              <EntityDialogHeader
                description="Give it a name and tell it what to do."
                icon={Bot}
                onClose={close}
                title="New agent"
              />
              <div className="grid min-h-0 grid-cols-[minmax(0,1fr)_23rem] max-[760px]:block max-[760px]:overflow-y-auto">
                <div className="flex min-h-0 flex-col gap-7 overflow-y-auto px-8 py-7 max-[760px]:px-4 max-[760px]:py-5">
                  <div className="flex items-center gap-5 max-[760px]:gap-3">
                    <FigureButton body={body} look={look} onOpen={() => setOpen(true)} />
                    <div className="flex min-w-0 flex-1 flex-col gap-1">
                      <Input
                        aria-label="Name"
                        className={cn(
                          FIELD,
                          "py-1.5 text-ui-title-lg leading-normal font-medium placeholder:text-subtle"
                        )}
                        onChange={event => patch({ name: event.target.value })}
                        placeholder="Name your agent"
                        value={draft.name}
                      />
                      <Input
                        aria-label="What it does"
                        className={cn(FIELD, "py-1 text-body text-fg-2 placeholder:text-subtle")}
                        onChange={event => patch({ description: event.target.value })}
                        placeholder="What does it do?"
                        value={draft.description}
                      />
                    </div>
                  </div>
                  <Instructions
                    onChange={instructions => patch({ instructions })}
                    runtime={draft.runtime}
                    value={draft.instructions}
                  />
                  <Advanced draft={draft} onChange={patch} />
                </div>
                <aside className="flex min-h-0 flex-col gap-6 overflow-y-auto bg-sunken p-6 max-[760px]:p-4">
                  <RunSettings
                    atLimit={false}
                    draft={draft}
                    onMode={mode => patch({ mode })}
                    onPlace={place => patch({ place })}
                    onRuntime={runtime => patch({ runtime })}
                  />
                  <div className="mt-auto flex flex-col gap-2 pt-2">
                    <Eyebrow>How it will look</Eyebrow>
                    <AgentPreview draft={shown} />
                  </div>
                </aside>
              </div>
              <EntityDialogFooter
                cancelLabel="Cancel"
                hint="Start it from any session."
                onCancel={close}
                onPrimary={() => window.location.assign(protoHref("agent-avatars", "everywhere"))}
                primaryDisabled={label === ""}
                primaryLabel="Create agent"
              />
              {/* Inside the dialog, so the two dialogs know each other and only one is modal. */}
              <AvatarChooserDialog
                body={body}
                inUse={CAST_IN_USE}
                initialPart={part}
                label={label}
                look={look}
                name={slug}
                onBody={setBody}
                onLook={setLook}
                onOpenChange={setOpen}
                open={open}
              />
            </DialogContent>
          </Dialog>
        }
      />
    </AvatarBridge>
  );
}
