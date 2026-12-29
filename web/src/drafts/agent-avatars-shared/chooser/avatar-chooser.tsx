/**
 * The chooser of an agent: its head and its body, two parts with the same steps. Each pick applies
 * at once. The state of the picks is with the owner of the agent.
 */
import { Dices, X } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  Dialog,
  DialogClose,
  DialogContent,
  DialogTitle,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  cn,
  dialogShellClass,
} from "@compozy/ui";

import { useMediaQuery } from "../../always-on-agents-shared/hooks/use-media-query";
import { BodyFigure } from "../bodies/figure";
import { bodyOf } from "../bodies/library";
import type { BodyLook } from "../bodies/contract";
import type { AgentLook, HeadMood } from "../contract";
import { AgentHead } from "../library/agent-head";
import { BodyPart } from "./body-part";
import { HeadPart } from "./head-part";
import { bodyName, nameOf, randomBody, randomLook, type LooksInUse } from "./model";
import { Preview } from "./preview";

const PHONE = "(max-width: 760px)";
const TAB_HEAD = 28;
const TAB_BODY = 38;
const PART =
  "flex min-w-0 flex-col gap-4 p-4 min-[761px]:min-h-0 min-[761px]:overflow-y-auto min-[761px]:px-5";

export type ChooserPart = "head" | "body";

export interface AvatarChooserProps {
  look: AgentLook;
  onLook: (next: AgentLook) => void;
  body: BodyLook;
  onBody: (next: BodyLook) => void;
  /** The name of the agent, for the title. */
  label: string;
  /** Its slug: the seed of its blobs. */
  name: string;
  /** The looks of the other agents. */
  inUse?: LooksInUse;
  initialPart?: ChooserPart;
}

const NO_LOOKS: LooksInUse = [];

/** One part, with its picture and its pick of now, so both parts are always in view. */
function PartTab({
  part,
  word,
  pick,
  picture,
}: {
  part: ChooserPart;
  word: string;
  pick: string;
  picture: ReactNode;
}) {
  return (
    <TabsTrigger className="h-14 min-w-0 justify-center px-3" value={part}>
      <span className="flex min-w-0 items-center gap-2.5">
        <span aria-hidden="true" className="grid size-9 shrink-0 place-items-center">
          {picture}
        </span>
        <span className="flex min-w-0 flex-col items-start text-left leading-tight">
          <span>{word}</span>
          <span className="max-w-full truncate text-meta font-normal text-muted-foreground">
            {pick}
          </span>
        </span>
      </span>
    </TabsTrigger>
  );
}

/** The panel, without a host. */
export function AvatarChooserPanel({
  look,
  onLook,
  body,
  onBody,
  label,
  name,
  inUse = NO_LOOKS,
  initialPart = "head",
}: AvatarChooserProps) {
  const phone = useMediaQuery(PHONE);
  const [part, setPart] = useState<ChooserPart>(initialPart);
  const [mood, setMood] = useState<HeadMood>("awake");
  const [roll, setRoll] = useState(0);
  const preview = (
    <Preview
      body={body}
      label={label}
      look={look}
      mood={mood}
      onMood={setMood}
      phone={phone}
      roll={roll}
    />
  );
  const parts = (
    <TabsList
      aria-label="Part"
      className="grid w-full grid-cols-2 gap-0 bg-popover data-[orientation=horizontal]:overflow-visible"
    >
      <PartTab
        part="head"
        pick={nameOf(look)}
        picture={<AgentHead look={look} size={TAB_HEAD} />}
        word="Head"
      />
      <PartTab
        part="body"
        pick={bodyName(body)}
        picture={
          <BodyFigure
            body={bodyOf(body.body)}
            color={body.color}
            look={look}
            pose="wait"
            size={TAB_BODY}
            still
          />
        }
        word="Body"
      />
    </TabsList>
  );
  const steps = (
    <>
      {/* The head keeps its place: a page of new blobs is not lost on a visit to the body. */}
      <TabsContent className={cn(PART, part !== "head" && "hidden")} keepMounted value="head">
        <HeadPart inUse={inUse} look={look} name={name} onLook={onLook} />
      </TabsContent>
      <TabsContent className={PART} value="body">
        <BodyPart body={body} look={look} onBody={onBody} phone={phone} />
      </TabsContent>
    </>
  );
  return (
    <>
      <Tabs
        className={cn(
          "min-h-0 gap-0",
          phone
            ? "block overflow-x-hidden overflow-y-auto overscroll-contain"
            : "grid grid-cols-[17.5rem_minmax(0,1fr)]"
        )}
        onValueChange={next => setPart(next as ChooserPart)}
        value={part}
      >
        {phone ? (
          <>
            <div className="sticky top-0 z-10">
              {preview}
              {parts}
            </div>
            {steps}
          </>
        ) : (
          <>
            {preview}
            <div className="grid h-[min(35rem,calc(100vh-8.25rem))] min-h-0 min-w-0 grid-rows-[auto_minmax(0,1fr)]">
              {parts}
              {steps}
            </div>
          </>
        )}
      </Tabs>
      <footer className="flex items-center justify-between gap-2 border-t border-line px-5 py-3 max-[760px]:px-4">
        <Button
          onClick={() => {
            setRoll(roll + 1);
            onLook(randomLook(look, inUse));
            onBody(randomBody([body.body]));
          }}
          size={phone ? "lg" : "sm"}
          type="button"
          variant="secondary"
        >
          <Dices aria-hidden="true" data-icon="inline-start" />
          Random
        </Button>
        <DialogClose render={<Button size={phone ? "lg" : "sm"} type="button" />}>Done</DialogClose>
      </footer>
    </>
  );
}

export interface AvatarChooserDialogProps extends AvatarChooserProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** In a dialog. On a phone it is a sheet from the bottom. */
export function AvatarChooserDialog({ open, onOpenChange, ...panel }: AvatarChooserDialogProps) {
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className={cn(
          dialogShellClass("lg"),
          "grid-rows-[auto_minmax(0,1fr)_auto] gap-0 overflow-hidden text-fg"
        )}
        showCloseButton={false}
        unframed
      >
        <header className="flex items-center justify-between gap-3 border-b border-line py-2.5 pr-3 pl-5 max-[760px]:pl-4">
          <DialogTitle className="min-w-0 truncate text-modal-title font-medium text-fg-strong">
            {panel.label ? `Avatar of ${panel.label}` : "Avatar of the new agent"}
          </DialogTitle>
          <DialogClose
            aria-label="Close"
            render={<Button size="icon-sm" type="button" variant="quiet" />}
          >
            <X aria-hidden="true" />
          </DialogClose>
        </header>
        <AvatarChooserPanel {...panel} />
      </DialogContent>
    </Dialog>
  );
}
