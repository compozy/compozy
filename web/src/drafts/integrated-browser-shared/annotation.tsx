import { useState, type CSSProperties } from "react";
import { Button, Eyebrow, Input, NativeSelect, Pill, Textarea, cn } from "@compozy/ui";
import { SlidersHorizontal, X } from "@compozy/ui/icons";
import { SessionVoiceButtonView } from "@/components/assistant-ui/session-voice-button-view";
import { session } from "@/systems/browser/mocks/browser-fixtures";
import { StorePage } from "./checkout";
import { visit, type Scene } from "./navigation";
import { SessionScene, type AnnotationDraft } from "./session";
import { BrowserScene } from "./window";

import { targetNames, modes, properties, type Target, type Style } from "./annotation-model";
import { useAnnotationEditor } from "./hooks/use-annotation-editor";

export function AnnotationScene(props: Scene) {
  const [result, setResult] = useState<AnnotationDraft>();
  if (result)
    return (
      <SessionScene
        state={result.sent ? "sent" : result.missing ? "missing" : "attached"}
        viewer={props.viewer}
        draft={result}
      />
    );
  return (
    <BrowserScene {...props} mode="annotate">
      <AnnotationEditor {...props} commit={setResult} />
    </BrowserScene>
  );
}

function AnnotationEditor({
  state,
  viewer,
  commit,
}: Scene & { commit: (draft: AnnotationDraft) => void }) {
  const editor = useAnnotationEditor({ state, viewer, commit });
  const { select, selected, style, editing } = editor;
  return (
    <div className="@container/annotation flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col @3xl/annotation:flex-row">
        <div className="relative min-h-0 min-w-0 flex-1">
          <div className="h-full overflow-auto">
            <StorePage
              disabled={viewer}
              onTarget={select}
              selected={selected}
              preview={style as CSSProperties}
            />
          </div>
          <AnnotationMarks editor={editor} viewer={viewer} />
        </div>
        <aside
          aria-label="Annotation tools"
          className="flex min-h-0 max-h-[55%] w-full max-w-[26rem] shrink-0 flex-col gap-3 self-end p-3 @3xl/annotation:max-h-full @3xl/annotation:self-stretch"
        >
          <AnnotationTools editor={editor} viewer={viewer} />
          {editing && <AnnotationPanel editor={editor} viewer={viewer} />}
        </aside>
      </div>
    </div>
  );
}

type EditorProps = { editor: ReturnType<typeof useAnnotationEditor>; viewer: boolean };

function AnnotationTools({ editor, viewer }: EditorProps) {
  const { tool, setTool } = editor;
  return (
    <div className="flex shrink-0 flex-wrap items-center gap-1 rounded-lg border border-line bg-popover p-1 shadow-pop">
      {modes.map(({ key, label, icon: Icon }) => (
        <Button
          key={key}
          variant="ghost"
          size="sm"
          disabled={viewer}
          title={label + " · " + key.toUpperCase()}
          aria-pressed={key === tool}
          onClick={() => setTool(key)}
        >
          <Icon />
          {label}
        </Button>
      ))}
      <Button
        variant="quiet"
        size="icon-sm"
        className="ms-auto"
        aria-label="Cancel annotation"
        onClick={() => visit("tab", "desktop")}
      >
        <X />
      </Button>
    </div>
  );
}

function AnnotationMarks({ editor, viewer }: EditorProps) {
  const { tool, marks, begin, extend, end } = editor;
  return (
    <svg
      aria-label="Browser annotation marks"
      viewBox="0 0 100 100"
      preserveAspectRatio="none"
      className={cn(
        "absolute inset-0 size-full touch-none cursor-crosshair text-info",
        (tool === "v" || viewer) && "pointer-events-none"
      )}
      onPointerDown={begin}
      onPointerMove={extend}
      onLostPointerCapture={end}
    >
      {marks.map(mark => {
        const start = mark.points[0]!;
        const end = mark.points.at(-1)!;
        return mark.region ? (
          <rect
            key={mark.id}
            x={Math.min(start.x, end.x)}
            y={Math.min(start.y, end.y)}
            width={Math.abs(start.x - end.x)}
            height={Math.abs(start.y - end.y)}
            vectorEffect="non-scaling-stroke"
            strokeWidth="2"
            stroke="currentColor"
            fill="currentColor"
            fillOpacity="0.08"
          />
        ) : (
          <polyline
            key={mark.id}
            points={mark.points.map(p => p.x + "," + p.y).join(" ")}
            vectorEffect="non-scaling-stroke"
            strokeWidth="3"
            stroke="currentColor"
            strokeLinejoin="round"
            strokeLinecap="round"
            fill="none"
          />
        );
      })}
    </svg>
  );
}

function AnnotationPanel({ editor, viewer }: EditorProps) {
  const { selected, marks, comment, setComment, expanded } = editor;
  return (
    <div className="flex min-h-0 flex-col rounded-lg border border-line bg-popover shadow-overlay">
      <div className="min-h-0 space-y-3 overflow-y-auto p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Eyebrow>Browser annotation</Eyebrow>
          <Pill>
            {selected.length} {selected.length === 1 ? "element" : "elements"} · {marks.length}{" "}
            marks
          </Pill>
        </div>
        <AnnotationTargets editor={editor} viewer={viewer} />
        <Textarea
          aria-label="Comment"
          placeholder="Describe the change"
          disabled={viewer}
          value={comment}
          maxLength={8000}
          onChange={e => setComment(e.target.value)}
        />
        <AnnotationControls editor={editor} viewer={viewer} />
        {expanded && <StyleFields editor={editor} viewer={viewer} />}
      </div>
      <AnnotationActions editor={editor} viewer={viewer} />
    </div>
  );
}

function AnnotationTargets({ editor, viewer }: EditorProps) {
  const { target, setTarget, selected, select } = editor;
  return (
    <div className="grid grid-cols-1 gap-2 @sm/annotation:grid-cols-2">
      <NativeSelect
        className="w-full min-w-0"
        aria-label="Target session"
        disabled={viewer || !target}
        value={target}
        onChange={e => setTarget(e.target.value)}
      >
        {target ? (
          <>
            <option>{session}</option>
            <option>Order history</option>
          </>
        ) : (
          <option value="">No active session</option>
        )}
      </NativeSelect>
      <NativeSelect
        className="w-full min-w-0"
        aria-label="Target element"
        value={selected[0] ?? ""}
        disabled={viewer}
        onChange={e => select(e.target.value as Target, false)}
      >
        {!selected.length && <option value="">Select element</option>}
        {targetNames.map(name => (
          <option key={name}>{name}</option>
        ))}
      </NativeSelect>
    </div>
  );
}

function AnnotationControls({ editor, viewer }: EditorProps) {
  const { expanded, setExpanded, phase, setPhase, setPending, missing } = editor;
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button
          variant="ghost"
          size="sm"
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
        >
          <SlidersHorizontal />
          Live styles
        </Button>
        <SessionVoiceButtonView
          disabled={viewer}
          phase={phase}
          elapsedMs={7000}
          limitMs={1800000}
          levels={[0.1, 0.4, 0.9, 0.3, 0.6, 0.3, 0.9, 0.5, 0.7, 0.2, 0.1, 0.5, 0.3]}
          onStart={() => setPhase("recording")}
          onStop={() => {
            setPhase("transcribing");
            setPending("dictation");
          }}
          onPause={() => setPhase("paused")}
          onResume={() => setPhase("recording")}
          onCancel={() => {
            setPhase("idle");
            setPending(undefined);
          }}
          failedParts={phase === "failed" ? 1 : 0}
          onKeepTranscribed={() => setPhase("idle")}
          onRetry={() => {
            setPhase("transcribing");
            setPending("dictation");
          }}
        />
      </div>
      <div aria-live="polite" className="text-meta text-muted-foreground empty:hidden">
        {phase === "failed"
          ? "One part failed. Retry or keep your text."
          : missing
            ? "The target is outside the viewport. Only the annotation will attach."
            : null}
      </div>
    </>
  );
}

function StyleFields({ editor, viewer }: EditorProps) {
  const { style, setStyle } = editor;
  return (
    <>
      <div className="grid grid-cols-2 gap-2">
        {(Object.keys(properties) as (keyof Style)[]).map(key => (
          <label key={key} className="text-meta text-muted-foreground">
            {properties[key]}
            {style[key] && " · Modified"}
            <Input
              disabled={viewer}
              className="mt-1"
              placeholder="Inherited"
              value={style[key] ?? ""}
              onChange={event => setStyle({ ...style, [key]: event.target.value })}
            />
          </label>
        ))}
      </div>
      <Button size="sm" variant="ghost" disabled={viewer} onClick={() => setStyle({})}>
        Reset styles
      </Button>
    </>
  );
}

function AnnotationActions({ editor, viewer }: EditorProps) {
  const { target, selected, marks, submit } = editor;
  const disabled = viewer || (!selected.length && !marks.length);
  return (
    <div className="flex shrink-0 flex-wrap justify-end gap-2 border-t border-line-soft px-4 py-3">
      <Button disabled={disabled} variant="secondary" onClick={() => submit(false)}>
        {target ? "Attach to session" : "Start session with annotation"}
      </Button>
      {target && (
        <Button disabled={disabled} onClick={() => submit(true)}>
          Send
        </Button>
      )}
    </div>
  );
}
