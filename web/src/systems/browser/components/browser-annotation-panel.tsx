import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState, type RefCallback } from "react";
import {
  Button,
  Checkbox,
  Eyebrow,
  Input,
  isImeKey,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  Pill,
  Textarea,
} from "@compozy/ui";
import { Eraser, MousePointerClick, Pencil, Square, SlidersHorizontal, X } from "@compozy/ui/icons";
import { SessionVoiceButtonView } from "@/components/assistant-ui/session-voice-button-view";
import { VoiceModelDialog } from "@/components/assistant-ui/session-voice-model-dialog";
import { useMeasuredWidth } from "@/hooks/use-measured-width";
import { MAX_RECORDING_MS } from "@/systems/session/hooks/use-voice-dictation";
import type { BrowserAnnotationEditor } from "../hooks/use-browser-annotations";
import { useBrowserAnnotationKeys } from "../hooks/use-browser-annotation-keys";
import { useBrowserDictation } from "../hooks/use-browser-dictation";
import { useKeptFocus } from "../hooks/use-desktop-layer";
import { AbovePage } from "./desktop-layers";

const toolsForLocale = (locale: Locale) =>
  [
    ["select", m.browser_select({}, { locale }), MousePointerClick],
    ["marquee", m.browser_marquee({}, { locale }), Square],
    ["draw", m.browser_draw({}, { locale }), Pencil],
    ["erase", m.browser_erase({}, { locale }), Eraser],
  ] as const;
const propertiesForLocale = (locale: Locale) => ({
  "font-family": m.browser_font({}, { locale }),
  "font-size": m.browser_size({}, { locale }),
  "font-weight": m.browser_weight({}, { locale }),
  "line-height": m.browser_line_height({}, { locale }),
  color: m.browser_text_color({}, { locale }),
  "background-color": m.browser_background({}, { locale }),
  opacity: m.browser_opacity({}, { locale }),
  "border-radius": m.browser_radius({}, { locale }),
  width: m.browser_width({}, { locale }),
  height: m.browser_height({}, { locale }),
  padding: m.browser_padding({}, { locale }),
  margin: m.browser_margin({}, { locale }),
  gap: m.browser_gap({}, { locale }),
  "text-align": m.browser_align({}, { locale }),
});
interface PanelProps {
  editor: BrowserAnnotationEditor;
}

interface ToolsProps extends PanelProps {
  voice: ReturnType<typeof useBrowserDictation>;
  expanded: boolean;
  onExpandedChange: (expanded: boolean) => void;
  commentRef: RefCallback<HTMLElement>;
}

/**
 * Puts the tools beside the page of a wide window, and above the page of a narrow one. A native
 * page gets new tools when the width changes, so the dictation and the open styles stay here.
 */
export function BrowserAnnotationPanel({ editor }: PanelProps) {
  const voice = useBrowserDictation(editor);
  const [expanded, setExpanded] = useState(false);
  const commentRef = useKeptFocus();
  const [probe, setProbe] = useState<HTMLElement | null>(null);
  // The container query that puts the tools beside the page also makes the probe wider.
  const covers = useMeasuredWidth(probe) === 1;
  return (
    <>
      <div ref={setProbe} aria-hidden className="absolute top-0 left-0 w-px @3xl/annotation:w-4" />
      <AbovePage className="z-3" covers={covers}>
        <AnnotationTools
          editor={editor}
          voice={voice}
          expanded={expanded}
          onExpandedChange={setExpanded}
          commentRef={commentRef}
        />
      </AbovePage>
    </>
  );
}

function AnnotationTools({ editor, voice, expanded, onExpandedChange, commentRef }: ToolsProps) {
  const locale = useLocale();

  const panel = useBrowserAnnotationKeys(editor, voice.dictation.phase === "idle");
  const {
    targets,
    marks,
    tool,
    setTool,
    busy,
    canCommit,
    comment,
    setComment,
    sessions,
    target,
    setTarget,
  } = editor;
  return (
    <aside
      ref={panel}
      tabIndex={-1}
      aria-label={m.browser_annotation_tools({}, { locale })}
      className="pointer-events-auto absolute right-0 bottom-0 z-20 flex min-h-0 max-h-[55%] w-full max-w-[26rem] shrink-0 flex-col gap-3 self-stretch p-3 outline-none @3xl/annotation:static @3xl/annotation:max-h-full"
    >
      <div className="flex shrink-0 flex-wrap items-center gap-1 rounded-lg border border-line bg-popover p-1 shadow-pop">
        {toolsForLocale(locale).map(([key, label, Icon]) => (
          <Button
            size="sm"
            variant="ghost"
            disabled={busy}
            aria-pressed={tool === key}
            onClick={() => setTool(key)}
            key={key}
          >
            <Icon />
            {label}
          </Button>
        ))}
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                size="icon-sm"
                variant="quiet"
                className="ml-auto"
                aria-label={m.browser_cancel_annotation({}, { locale })}
                disabled={busy}
                onClick={editor.cancel}
              >
                <X />
              </Button>
            }
          />
          <TooltipContent>{m.browser_cancel_annotation({}, { locale })}</TooltipContent>
        </Tooltip>
      </div>
      <div className="flex min-h-0 flex-col rounded-lg border border-line bg-popover shadow-overlay">
        <div className="min-h-0 space-y-3 overflow-y-auto p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Eyebrow>{m.browser_browser_annotation({}, { locale })}</Eyebrow>
            <Pill>
              {targets.length}{" "}
              {targets.length === 1
                ? m.browser_element({}, { locale })
                : m.browser_elements({}, { locale })}{" "}
              · {marks.length}{" "}
              {marks.length === 1
                ? m.browser_mark({}, { locale })
                : m.browser_marks({}, { locale })}
            </Pill>
          </div>
          {targets.map(({ element }) => (
            <div
              key={element.target_id}
              className="flex items-center justify-between gap-2 text-small-body"
            >
              <Tooltip>
                <TooltipTrigger render={<span className="truncate" />}>
                  {element.component_name || element.summary || element.selector}
                </TooltipTrigger>
                <TooltipContent>
                  {[element.selector, element.source].filter(Boolean).join(" · ")}
                </TooltipContent>
              </Tooltip>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      size="icon-xs"
                      variant="quiet"
                      disabled={busy}
                      aria-label={m.browser_remove_title({ title: element.selector }, { locale })}
                      onClick={() =>
                        editor.setTargets(items =>
                          items.filter(t => t.element.target_id !== element.target_id)
                        )
                      }
                    >
                      <X />
                    </Button>
                  }
                />
                <TooltipContent>{m.browser_remove_selection({}, { locale })}</TooltipContent>
              </Tooltip>
            </div>
          ))}
          <Textarea
            ref={commentRef}
            aria-label={m.browser_comment({}, { locale })}
            placeholder={m.browser_describe_the_change({}, { locale })}
            disabled={busy}
            maxLength={8000}
            value={comment}
            onChange={e => setComment(e.target.value)}
          />
          <div className="flex flex-wrap items-center gap-2">
            {!sessions.length && editor.createSession ? (
              <Button variant="secondary" size="sm" disabled={busy} onClick={editor.createSession}>
                {m.browser_start_session({}, { locale })}
              </Button>
            ) : (
              <Select
                items={sessions.map(item => ({ value: item.id, label: item.title }))}
                value={target || null}
                disabled={busy || !sessions.length}
                onValueChange={value => {
                  if (value) setTarget(value);
                }}
              >
                <SelectTrigger size="sm" aria-label={m.browser_target_session({}, { locale })}>
                  <SelectValue placeholder={m.browser_choose_session({}, { locale })} />
                </SelectTrigger>
                <SelectContent>
                  {sessions.map(item => (
                    <SelectItem key={item.id} value={item.id}>
                      {item.title}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            <Button
              variant="ghost"
              size="sm"
              aria-expanded={expanded}
              disabled={targets.length !== 1 || busy}
              onClick={() => onExpandedChange(!expanded)}
            >
              <SlidersHorizontal />
              {m.browser_live_styles({}, { locale })}
            </Button>
            <AnnotationVoice editor={editor} voice={voice} />
          </div>
          {expanded && targets.length === 1 && (
            <LiveStyles
              key={targets[0]?.element.target_id}
              editor={editor}
              onApply={() => panel.current?.focus({ preventScroll: true })}
            />
          )}
          {editor.incognito && (
            <label className="flex items-start gap-2 text-small-body">
              <Checkbox
                checked={editor.confirmed}
                onCheckedChange={v => editor.setConfirmed(v === true)}
              />
              {m.browser_save_this_private_image_in_the_session({}, { locale })}
            </label>
          )}
        </div>
        <div className="flex shrink-0 flex-wrap justify-end gap-2 border-t border-line-soft px-4 py-3">
          <Button
            variant="secondary"
            disabled={!canCommit || voice.dictation.phase !== "idle"}
            onClick={() => editor.submit(false)}
          >
            {target === "__new__"
              ? m.browser_start_session_with_annotation({}, { locale })
              : m.browser_attach_to_session({}, { locale })}
          </Button>
          {editor.canSend && (
            <Button
              disabled={!canCommit || voice.dictation.phase !== "idle"}
              onClick={() => editor.submit(true)}
            >
              {m.browser_send({}, { locale })}
            </Button>
          )}
        </div>
      </div>
    </aside>
  );
}

function LiveStyles({ editor, onApply }: PanelProps & { onApply: () => void }) {
  const locale = useLocale();

  const element = editor.targets[0]?.element;
  if (!element) return null;
  const inherited = new Map(
    (element.styles ?? "").split(";").map(pair => {
      const at = pair.indexOf(":");
      return [pair.slice(0, at).trim(), pair.slice(at + 1).trim()] as const;
    })
  );
  return (
    <div className="grid grid-cols-2 gap-2">
      {Object.entries(propertiesForLocale(locale)).map(([property, label]) => {
        const previous = editor.styles[element.target_id + "-" + property];
        return (
          <label key={property} className="text-meta text-muted-foreground">
            {label}
            {previous !== undefined && m.browser_modified({}, { locale })}
            <Input
              aria-label={label}
              className="mt-1"
              maxLength={4000}
              key={previous ?? "original"}
              defaultValue={previous}
              placeholder={inherited.get(property) || m.browser_inherited({}, { locale })}
              onKeyDown={event => {
                if (event.key === "Enter" && !isImeKey(event)) onApply();
              }}
              onBlur={event => {
                const value = event.target.value.trim();
                if (value !== (previous ?? ""))
                  editor.preview({ targetId: element.target_id, property, value });
              }}
            />
            {previous !== undefined && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={editor.busy}
                aria-label={m.browser_reset_label({ label }, { locale })}
                onClick={() =>
                  editor.preview({
                    targetId: element.target_id,
                    property,
                    value: inherited.get(property) ?? "",
                  })
                }
              >
                {m.browser_reset({}, { locale })}
              </Button>
            )}
          </label>
        );
      })}
    </div>
  );
}
function AnnotationVoice({ editor, voice }: Pick<ToolsProps, "editor" | "voice">) {
  const { engine, dictation, elapsedMs, levels, notice, start } = voice;
  if (engine.kind === "none") return null;
  return (
    <>
      <SessionVoiceButtonView
        phase={dictation.phase}
        elapsedMs={elapsedMs}
        limitMs={MAX_RECORDING_MS}
        levels={levels}
        atLimit={dictation.atLimit}
        disabled={editor.busy}
        onStart={start}
        onStop={dictation.stop}
        onPause={dictation.pause}
        onResume={dictation.resume}
        onCancel={() => dictation.cancel()}
        failedParts={dictation.failedParts}
        onRetry={dictation.retry}
        onKeepTranscribed={dictation.keepTranscribed}
      />
      <VoiceModelDialog
        step={engine.step}
        model={engine.model}
        error={engine.error}
        accept={engine.accept}
        close={engine.close}
      />
      <span aria-live="polite" className="text-meta text-muted-foreground empty:hidden">
        {notice}
      </span>
    </>
  );
}
