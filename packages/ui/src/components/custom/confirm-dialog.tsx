"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useMergedRefs } from "@base-ui/utils/useMergedRefs";
import * as React from "react";

import { DIALOG_ICON_WELL_TONE, DIALOG_TONE_EYEBROW, type DialogTone } from "../../lib/dialog-tone";
import { cn } from "../../lib/utils";
import { Alert, AlertDescription } from "../alert";
import { Button } from "../button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "../dialog";
import { Field, FieldContent, FieldDescription, FieldLabel } from "../field";
import { Input } from "../input";
import { Eyebrow } from "./eyebrow";
import { KindIcon } from "./kind-icon";

type ConfirmDialogTone = DialogTone;
type ConfirmDialogIconTone = DialogTone;
type ConfirmDialogNoteTone = "info" | "warning" | "brand" | "neutral";
type ConfirmDialogIcon = React.ComponentType<{ className?: string }>;
type DataAttributes = {
  [key: `data-${string}`]: string | number | boolean | undefined;
};

/** A second way to proceed, between cancel and confirm: "Keep processes running" beside "Stop all". */
interface ConfirmDialogAlternateAction {
  label: React.ReactNode;
  onSelect: () => void | Promise<void>;
  icon?: ConfirmDialogIcon;
  buttonProps?: React.ComponentProps<typeof Button> & DataAttributes;
}

interface ConfirmDialogProps {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: React.ComponentProps<typeof Dialog>["onOpenChange"];
  title: React.ReactNode;
  description?: React.ReactNode;
  confirmLabel: React.ReactNode;
  cancelLabel: React.ReactNode;
  tone?: ConfirmDialogTone;
  confirmTyping?: string;
  onConfirm: () => void | Promise<void>;
  isPending?: boolean;
  note?: React.ReactNode;
  noteTone?: ConfirmDialogNoteTone;
  error?: React.ReactNode;
  confirmIcon?: ConfirmDialogIcon;
  /** Identity well (26 px) before the title block. Tone chrome comes from `iconTone`. */
  icon?: ConfirmDialogIcon;
  /** Paints the icon well only. Defaults from `tone`; `neutral` is the mint identity well. */
  iconTone?: ConfirmDialogIconTone;
  /** Header sibling above `DialogTitle` — never nested inside the accessible name. */
  eyebrow?: React.ReactNode;
  /** Left-aligned footer slot (icon + mono micro) sharing the ruled row. */
  footNote?: React.ReactNode;
  className?: string;
  contentProps?: Omit<React.ComponentProps<typeof DialogContent>, "children"> & DataAttributes;
  titleProps?: React.ComponentProps<typeof DialogTitle> & DataAttributes;
  descriptionProps?: React.ComponentProps<typeof DialogDescription> & DataAttributes;
  cancelButtonProps?: React.ComponentProps<typeof Button> & DataAttributes;
  confirmButtonProps?: React.ComponentProps<typeof Button> & DataAttributes;
  confirmInputProps?: React.ComponentProps<typeof Input> & DataAttributes;
  noteProps?: React.ComponentProps<"div"> & DataAttributes;
  errorProps?: React.ComponentProps<"div"> & DataAttributes;
  /**
   * Extra content inside the dialog body, between the note and the footer — a
   * mode choice, a payload field, a machine trail. `children` is the Dialog's
   * trigger slot, so anything meant to appear *inside* the dialog belongs here.
   */
  body?: React.ReactNode;
  bodyProps?: React.ComponentProps<"div"> & DataAttributes;
  /**
   * A third choice rendered as an outline button between cancel and confirm. It
   * shares the confirm's pending lock; the dialog still opens on cancel.
   */
  alternateAction?: ConfirmDialogAlternateAction;
  children?: React.ReactNode;
}

function resolveIconTone(
  iconTone: ConfirmDialogIconTone | undefined,
  tone: ConfirmDialogTone
): ConfirmDialogIconTone {
  if (iconTone) return iconTone;
  if (tone === "destructive") return "destructive";
  if (tone === "warning") return "warning";
  if (tone === "brand") return "brand";
  return "neutral";
}

function ConfirmDialogTitleBlock({
  title,
  description,
  eyebrow,
  tone,
  hasIcon,
  titleProps,
  descriptionProps,
}: Pick<
  ConfirmDialogProps,
  "title" | "description" | "eyebrow" | "titleProps" | "descriptionProps"
> & {
  tone: ConfirmDialogTone;
  hasIcon: boolean;
}) {
  const { className: titleClassName, ...restTitleProps } = titleProps ?? {};
  const { className: descriptionClassName, ...restDescriptionProps } = descriptionProps ?? {};
  return (
    <>
      {eyebrow ? <Eyebrow className={DIALOG_TONE_EYEBROW[tone]}>{eyebrow}</Eyebrow> : null}
      <DialogTitle {...restTitleProps} className={cn(eyebrow ? "mt-1" : undefined, titleClassName)}>
        {title}
      </DialogTitle>
      {description ? (
        <DialogDescription
          {...restDescriptionProps}
          className={cn(eyebrow || hasIcon ? "mt-1" : undefined, descriptionClassName)}
        >
          {description}
        </DialogDescription>
      ) : null}
    </>
  );
}

/** Note alert and caller body between the header and the footer; renders nothing when both are empty. */
function ConfirmDialogStack({
  note,
  noteTone,
  noteProps,
  body,
  bodyProps,
}: Pick<ConfirmDialogProps, "note" | "noteProps" | "body" | "bodyProps"> & {
  noteTone: ConfirmDialogNoteTone;
}) {
  if (!note && !body) return null;
  const { className: noteClassName, ...restNoteProps } = noteProps ?? {};
  const { className: bodyClassName, ...restBodyProps } = bodyProps ?? {};
  return (
    <div data-slot="confirm-dialog-stack" className="flex min-w-0 flex-col gap-4 px-5 pt-4 pb-5">
      {note ? (
        <Alert
          variant={noteTone === "neutral" ? "default" : noteTone}
          role="note"
          {...restNoteProps}
          className={cn("text-form-hint leading-normal", noteClassName)}
        >
          <AlertDescription>{note}</AlertDescription>
        </Alert>
      ) : null}
      {body ? (
        <div
          data-slot="confirm-dialog-body"
          {...restBodyProps}
          className={cn("flex min-w-0 flex-col gap-3", bodyClassName)}
        >
          {body}
        </div>
      ) : null}
    </div>
  );
}

function ConfirmDialogTypingField({
  confirmTyping,
  typedValue,
  onTypedValueChange,
  inputRef,
  confirmInputProps,
}: {
  confirmTyping: string;
  typedValue: string;
  onTypedValueChange: (value: string) => void;
  inputRef: React.Ref<HTMLInputElement>;
  confirmInputProps: ConfirmDialogProps["confirmInputProps"];
}) {
  const locale = useLocale();
  // Keep the exact confirmation text in its own span, at the position the translation specifies.
  const [before, after] = m
    .ui_controls_confirmation_instruction({ value: "\uFFFC" }, { locale })
    .split("\uFFFC");
  const inputId = confirmInputProps?.id ?? "confirm-dialog-typing";
  return (
    <div className="px-5 py-4">
      <Field>
        <FieldContent>
          <FieldLabel htmlFor={inputId}>{m.ui_controls_type_to_confirm({}, { locale })}</FieldLabel>
          <FieldDescription>
            {before}
            <span className="font-mono">{confirmTyping}</span>
            {after}
          </FieldDescription>
        </FieldContent>
        <Input
          autoComplete="off"
          {...confirmInputProps}
          id={inputId}
          ref={inputRef}
          onChange={event => {
            onTypedValueChange(event.target.value);
            confirmInputProps?.onChange?.(event);
          }}
          value={typedValue}
        />
      </Field>
    </div>
  );
}

function ConfirmDialogError({
  error,
  errorProps,
}: Pick<ConfirmDialogProps, "error" | "errorProps">) {
  if (!error) return null;
  const { className: errorClassName, ...restErrorProps } = errorProps ?? {};
  return (
    <div className="border-t border-line px-5 py-3">
      <Alert
        variant="destructive"
        {...restErrorProps}
        className={cn("text-form-hint leading-normal", errorClassName)}
      >
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    </div>
  );
}

function ConfirmDialogFooter({
  footNote,
  cancelLabel,
  cancelRef,
  cancelButtonProps,
  confirmLabel,
  confirmIcon: ConfirmIcon,
  confirmBlocked,
  confirmVariant,
  confirmButtonProps,
  onConfirm,
  alternateAction,
  isPending,
}: Pick<
  ConfirmDialogProps,
  | "footNote"
  | "cancelLabel"
  | "cancelButtonProps"
  | "confirmLabel"
  | "confirmIcon"
  | "confirmButtonProps"
  | "onConfirm"
  | "alternateAction"
> & {
  cancelRef: React.Ref<HTMLButtonElement>;
  confirmBlocked: boolean;
  confirmVariant: React.ComponentProps<typeof Button>["variant"];
  isPending: boolean;
}) {
  return (
    <DialogFooter
      variant="ruled"
      className={cn(
        "sm:flex-wrap",
        footNote && "sm:justify-between max-[760px]:flex-col max-[760px]:items-stretch"
      )}
    >
      {footNote ? (
        <div
          data-slot="confirm-dialog-footnote"
          className="flex min-w-0 grow basis-auto items-center gap-1.5 font-mono text-mono-id text-muted-foreground [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-faint"
        >
          {footNote}
        </div>
      ) : null}
      <div
        className="flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2 [&>button]:h-auto [&>button]:min-h-button-default [&>button]:max-w-full [&>button]:whitespace-normal max-[760px]:[&>button]:min-h-button-cta-lg"
        data-slot="confirm-dialog-actions"
      >
        <DialogClose
          ref={cancelRef}
          render={<Button type="button" variant="ghost" {...cancelButtonProps} />}
        >
          {cancelLabel}
        </DialogClose>
        {alternateAction ? (
          <ConfirmDialogAlternateButton action={alternateAction} disabled={isPending} />
        ) : null}
        <Button
          disabled={confirmBlocked}
          type="button"
          variant={confirmVariant}
          {...confirmButtonProps}
          onClick={event => {
            confirmButtonProps?.onClick?.(event);
            if (event.defaultPrevented) return;
            runConfirmDialogAction(onConfirm);
          }}
        >
          {ConfirmIcon ? <ConfirmIcon /> : null}
          {confirmLabel}
        </Button>
      </div>
    </DialogFooter>
  );
}

/**
 * Runs a confirm or alternate handler. A rejected promise is reported rather
 * than left unhandled; callers that need to show the failure handle it inside
 * their handler and pass `error`.
 */
function runConfirmDialogAction(action: () => void | Promise<void>): void {
  // Called synchronously, as the click handler always has; only the returned promise is observed.
  void Promise.resolve(action()).catch((error: unknown) => {
    console.error("Confirm dialog action failed", error);
  });
}

function ConfirmDialogAlternateButton({
  action,
  disabled,
}: {
  action: ConfirmDialogAlternateAction;
  disabled: boolean;
}) {
  const { icon: AlternateIcon, buttonProps } = action;
  return (
    <Button
      type="button"
      variant="outline"
      {...buttonProps}
      // The pending lock wins over a caller's `disabled: false`.
      disabled={disabled || Boolean(buttonProps?.disabled)}
      onClick={event => {
        buttonProps?.onClick?.(event);
        if (event.defaultPrevented) return;
        runConfirmDialogAction(action.onSelect);
      }}
    >
      {AlternateIcon ? <AlternateIcon /> : null}
      {action.label}
    </Button>
  );
}

function ConfirmDialog({
  open,
  defaultOpen,
  onOpenChange,
  title,
  description,
  confirmLabel,
  cancelLabel,
  tone = "destructive",
  confirmTyping,
  onConfirm,
  isPending = false,
  note,
  noteTone = "info",
  error,
  confirmIcon,
  icon: Icon,
  iconTone,
  eyebrow,
  footNote,
  className,
  contentProps,
  titleProps,
  descriptionProps,
  cancelButtonProps,
  confirmButtonProps,
  confirmInputProps,
  noteProps,
  errorProps,
  body,
  bodyProps,
  alternateAction,
  children,
}: ConfirmDialogProps) {
  const [typedValue, setTypedValue] = React.useState("");
  // Alert-dialog safety: open on the least destructive action, so a reflexive
  // Enter never confirms. Named explicitly under the popup-first dialog policy.
  // A typed confirmation opens on its input instead: typing is the next step,
  // and the confirm action stays disabled until the text matches.
  const cancelRef = React.useRef<HTMLButtonElement | null>(null);
  const typingRef = React.useRef<HTMLInputElement | null>(null);
  const mergedTypingRef = useMergedRefs(typingRef, confirmInputProps?.ref);
  const requiresTyping = typeof confirmTyping === "string" && confirmTyping.length > 0;
  const confirmBlocked = isPending || (requiresTyping && typedValue !== confirmTyping);
  const resolvedIconTone = resolveIconTone(iconTone, tone);
  const handleOpenChange: React.ComponentProps<typeof Dialog>["onOpenChange"] = (
    nextOpen,
    details
  ) => {
    if (!nextOpen) {
      setTypedValue("");
    }
    onOpenChange?.(nextOpen, details);
  };

  const { className: contentClassName, ...restContentProps } = contentProps ?? {};

  const titleBlock = (
    <ConfirmDialogTitleBlock
      description={description}
      descriptionProps={descriptionProps}
      eyebrow={eyebrow}
      hasIcon={Boolean(Icon)}
      title={title}
      titleProps={titleProps}
      tone={tone}
    />
  );

  return (
    <Dialog defaultOpen={defaultOpen} onOpenChange={handleOpenChange} open={open}>
      {children}
      <DialogContent
        showCloseButton={false}
        unframed
        initialFocus={requiresTyping ? typingRef : cancelRef}
        {...restContentProps}
        className={cn(
          "max-h-[calc(100%-2rem)] w-[calc(100%-2rem)] auto-rows-max overflow-y-auto overscroll-contain wrap-anywhere sm:max-w-md",
          className,
          contentClassName
        )}
      >
        <DialogHeader variant="ruled">
          {Icon ? (
            <div className="flex items-start gap-3">
              <KindIcon
                aria-hidden="true"
                className={DIALOG_ICON_WELL_TONE[resolvedIconTone]}
                data-icon-tone={resolvedIconTone}
                data-slot="confirm-dialog-icon"
                icon={Icon}
                tone="well"
              />
              <div className="min-w-0 flex-1">{titleBlock}</div>
            </div>
          ) : (
            titleBlock
          )}
        </DialogHeader>
        <ConfirmDialogStack
          body={body}
          bodyProps={bodyProps}
          note={note}
          noteProps={noteProps}
          noteTone={noteTone}
        />
        {requiresTyping ? (
          <ConfirmDialogTypingField
            confirmInputProps={confirmInputProps}
            confirmTyping={confirmTyping}
            inputRef={mergedTypingRef}
            onTypedValueChange={setTypedValue}
            typedValue={typedValue}
          />
        ) : null}
        <ConfirmDialogError error={error} errorProps={errorProps} />
        <ConfirmDialogFooter
          cancelButtonProps={cancelButtonProps}
          cancelLabel={cancelLabel}
          cancelRef={cancelRef}
          confirmBlocked={confirmBlocked}
          confirmButtonProps={confirmButtonProps}
          confirmIcon={confirmIcon}
          confirmLabel={confirmLabel}
          confirmVariant={tone === "destructive" || tone === "warning" ? "destructive" : "default"}
          footNote={footNote}
          onConfirm={onConfirm}
          alternateAction={alternateAction}
          isPending={isPending}
        />
      </DialogContent>
    </Dialog>
  );
}

export { ConfirmDialog };
export type {
  ConfirmDialogAlternateAction,
  ConfirmDialogIconTone,
  ConfirmDialogNoteTone,
  ConfirmDialogProps,
  ConfirmDialogTone,
};
