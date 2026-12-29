/**
 * The look chooser of an agent: its head and, for an always-on agent, its body. Both parts have the
 * same steps, and no part changes the other one. Each pick applies at once, and the owner of the
 * agent keeps the picks.
 */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import * as m from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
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
import { AgentHead } from "@compozy/ui/agent-looks";
import { Dices, X } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { useMediaQuery } from "@/hooks/use-media-query";
import { PROFILE_IDENTITY_SWATCHES, profileSpriteUrl } from "@/systems/profiles";

import { drawnLook } from "../lib/agent-create-identity";
import { NO_LOOKS, randomAppearance, withHead, type LooksInUse } from "../lib/agent-look-model";
import { LazyBodyPart, LazyBodyWord } from "./agent-look/body-lazy";
import { HeadPart } from "./agent-look/head-part";
import { LookFigure } from "./agent-look/look-figure";
import type { LookPose } from "./agent-look/look-poses";
import { LookPreview } from "./agent-look/look-preview";
import { headName } from "./agent-look/look-words";

const PHONE = "(max-width: 760px)";
const TAB_HEAD = 28;
const TAB_BODY = 38;
const PART =
  "flex min-w-0 flex-col gap-4 p-4 min-[761px]:min-h-0 min-[761px]:overflow-y-auto min-[761px]:px-5";
const COLORS = PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value);

type ChooserPart = "head" | "body";

export interface AgentAvatarChooserProps {
  appearance: AgentAvatarAppearance;
  onChange: (next: AgentAvatarAppearance) => void;
  /** Only an always-on agent has a body. */
  alwaysOn: boolean;
  /** The name of the agent on the screen. It is empty for a new agent without one. */
  label: string;
  /** Its slug: the seed of its blobs, and of its body when it never chose one. */
  name: string;
  /** The looks of the other agents of the profile. */
  inUse?: LooksInUse;
}

/** One part, with its picture and its pick of now, so both parts are always in view. */
function PartTab({
  part,
  word,
  pick,
  picture,
}: {
  part: ChooserPart;
  word: string;
  pick: ReactNode;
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

/** The panel, without a host. It remembers the look that it opened with. */
function ChooserPanel({
  appearance,
  onChange,
  alwaysOn,
  label,
  name,
  inUse = NO_LOOKS,
}: AgentAvatarChooserProps) {
  const locale = useLocale();
  const phone = useMediaQuery(PHONE);
  const [opening] = useState(() => appearance);
  const [part, setPart] = useState<ChooserPart>("head");
  const [pose, setPose] = useState<LookPose["pose"]>("wait");
  const [roll, setRoll] = useState(0);
  const shown = drawnLook(appearance, opening, COLORS);

  const preview = (
    <LookPreview
      alwaysOn={alwaysOn}
      appearance={shown}
      label={label}
      name={name}
      onPose={setPose}
      phone={phone}
      pose={pose}
      roll={roll}
    />
  );
  const head = (
    <HeadPart
      inUse={inUse}
      look={appearance}
      name={name}
      onLook={next => onChange(withHead(appearance, next))}
    />
  );
  const parts = alwaysOn ? (
    <TabsList
      aria-label={m.agent_looks_chooser_part({}, { locale })}
      className="grid w-full grid-cols-2 gap-0 bg-popover data-[orientation=horizontal]:overflow-visible"
    >
      <PartTab
        part="head"
        pick={headName(appearance, locale)}
        picture={<AgentHead look={shown} size={TAB_HEAD} spriteUrl={profileSpriteUrl} />}
        word={m.agent_looks_chooser_head({}, { locale })}
      />
      <PartTab
        part="body"
        pick={<LazyBodyWord appearance={appearance} name={name} />}
        picture={<LookFigure alwaysOn appearance={shown} name={name} size={TAB_BODY} still />}
        word={m.agent_looks_chooser_body({}, { locale })}
      />
    </TabsList>
  ) : null;
  const steps = alwaysOn ? (
    <>
      {/* The head keeps its place: a page of new blobs is not lost on a visit to the body. */}
      <TabsContent className={cn(PART, part !== "head" && "hidden")} keepMounted value="head">
        {head}
      </TabsContent>
      <TabsContent className={PART} value="body">
        <LazyBodyPart
          appearance={shown}
          name={name}
          // It draws the shown head. The head of now stays as it is.
          onChange={next => onChange(withHead(next, appearance))}
          phone={phone}
        />
      </TabsContent>
    </>
  ) : (
    <div className={PART}>{head}</div>
  );
  const frame = cn(
    "min-h-0 gap-0",
    phone
      ? "block overflow-x-hidden overflow-y-auto overscroll-contain"
      : "grid grid-cols-[17.5rem_minmax(0,1fr)]"
  );
  const content = phone ? (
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
      <div
        className={cn(
          "grid h-[min(35rem,calc(100vh-8.25rem))] min-h-0 min-w-0",
          alwaysOn ? "grid-rows-[auto_minmax(0,1fr)]" : "grid-rows-[minmax(0,1fr)]"
        )}
      >
        {parts}
        {steps}
      </div>
    </>
  );
  return (
    <>
      {alwaysOn ? (
        <Tabs className={frame} onValueChange={next => setPart(next as ChooserPart)} value={part}>
          {content}
        </Tabs>
      ) : (
        <div className={frame}>{content}</div>
      )}
      <footer className="flex items-center justify-between gap-2 border-t border-line px-5 py-3 max-[760px]:px-4">
        <Button
          data-testid="agent-look-random"
          onClick={() => {
            setRoll(roll + 1);
            onChange(randomAppearance(appearance, inUse, alwaysOn));
          }}
          size={phone ? "lg" : "sm"}
          type="button"
          variant="secondary"
        >
          <Dices aria-hidden="true" data-icon="inline-start" />
          {m.agent_looks_chooser_random({}, { locale })}
        </Button>
        <DialogClose
          data-testid="agent-look-done"
          render={<Button size={phone ? "lg" : "sm"} type="button" />}
        >
          {m.agent_looks_chooser_done({}, { locale })}
        </DialogClose>
      </footer>
    </>
  );
}

export interface AgentAvatarChooserDialogProps extends AgentAvatarChooserProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** In a dialog. On a phone it is a sheet from the bottom. */
export function AgentAvatarChooserDialog({
  open,
  onOpenChange,
  ...panel
}: AgentAvatarChooserDialogProps) {
  const locale = useLocale();
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className={cn(
          dialogShellClass("lg"),
          "grid-rows-[auto_minmax(0,1fr)_auto] gap-0 overflow-hidden text-fg"
        )}
        data-testid="agent-look-chooser"
        showCloseButton={false}
        unframed
      >
        <header className="flex items-center justify-between gap-3 border-b border-line py-2.5 pr-3 pl-5 max-[760px]:pl-4">
          <DialogTitle className="min-w-0 truncate text-modal-title font-medium text-fg-strong">
            {panel.label
              ? m.agent_looks_chooser_title_named({ name: panel.label }, { locale })
              : m.agent_looks_chooser_title_new({}, { locale })}
          </DialogTitle>
          <DialogClose
            aria-label={m.agent_looks_chooser_close({}, { locale })}
            render={<Button size="icon-sm" type="button" variant="quiet" />}
          >
            <X aria-hidden="true" />
          </DialogClose>
        </header>
        <ChooserPanel {...panel} />
      </DialogContent>
    </Dialog>
  );
}
