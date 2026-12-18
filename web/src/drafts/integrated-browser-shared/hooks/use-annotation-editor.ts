import { useEffect, useEffectEvent, useRef, useState, type PointerEvent } from "react";
import { session } from "@/systems/browser/mocks/browser-fixtures";
import type { VoiceDictationPhase } from "@/systems/session/lib/voice-dictation-types";
import { modes, type Style, type Target } from "../annotation-model";
import { visit, type Scene } from "../navigation";
import type { AnnotationDraft } from "../session";

type Point = { x: number; y: number };
type Mark = { id: number; points: Point[]; region: boolean };
const sample: Mark = {
  id: 0,
  points: [
    { x: 56, y: 59 },
    { x: 65, y: 63 },
    { x: 80, y: 60 },
    { x: 86, y: 65 },
  ],
  region: false,
};

function point(event: PointerEvent<SVGSVGElement>): Point {
  const bounds = event.currentTarget.getBoundingClientRect();
  return {
    x: ((event.clientX - bounds.left) * 100) / bounds.width,
    y: ((event.clientY - bounds.top) * 100) / bounds.height,
  };
}

export function useAnnotationEditor({
  state,
  viewer,
  commit,
}: Scene & { commit: (draft: AnnotationDraft) => void }) {
  const [tool, setTool] = useState(state === "marquee" ? "r" : state === "draw" ? "d" : "v");
  const [selected, setSelected] = useState<Target[]>(
    state === "multiple" ? ["PayButton", "OrderTotal"] : ["PayButton"]
  );
  const [target, setTarget] = useState(state === "no-session" ? "" : session);
  const [comment, setComment] = useState(
    state === "hover" ? "" : "Keep the total visible above the payment button on mobile."
  );
  const [style, setStyle] = useState<Style>(
    state === "styles" ? { borderRadius: "8px", fontWeight: "600" } : {}
  );
  const [expanded, setExpanded] = useState(state === "styles");
  const [phase, setPhase] = useState<VoiceDictationPhase>(
    state === "voice-error"
      ? "failed"
      : state === "recording" || state === "transcribing"
        ? state
        : "idle"
  );
  const [marks, setMarks] = useState<Mark[]>(
    state === "draw"
      ? [sample]
      : state === "marquee"
        ? [
            {
              id: 0,
              region: true,
              points: [
                { x: 48, y: 32 },
                { x: 88, y: 72 },
              ],
            },
          ]
        : []
  );
  const [editing, setEditing] = useState(state !== "hover");
  const drag = useRef<number | null>(null);
  const [pending, setPending] = useState<"send" | "attach" | "dictation">();
  const voiceText = "Add more space above the button.";
  const missing = state === "capture-failed";
  function finish(sent: boolean, text = comment) {
    if (viewer || (!marks.length && !selected.length)) return;
    commit({
      target: target || "New session",
      comment: text,
      selected,
      style,
      missing,
      sent,
      marks: marks.length,
    });
  }

  function submit(sent: boolean) {
    if (["transcribing", "recording", "paused"].includes(phase)) {
      setPhase("transcribing");
      setPending(sent ? "send" : "attach");
    } else finish(sent);
  }
  const finishDictation = useEffectEvent(finish);
  useEffect(() => {
    if (!pending) return;
    const timer = window.setTimeout(() => {
      const text = [comment, voiceText].filter(Boolean).join(" ");
      setComment(text);
      setPhase("idle");
      setPending(undefined);
      if (pending !== "dictation") finishDictation(pending === "send", text);
    }, 700);
    return () => window.clearTimeout(timer);
  }, [pending, comment]);

  function select(item: Target, multiple: boolean) {
    if (viewer) return;
    setEditing(true);
    setSelected(current =>
      !multiple
        ? [item]
        : current.includes(item)
          ? current.filter(known => known !== item)
          : [...current, item].slice(0, 50)
    );
  }

  const onShortcut = useEffectEvent((event: KeyboardEvent) => {
    if (event.isComposing || event.defaultPrevented) return;
    if (event.key === "Escape") visit("tab", "desktop");
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
      event.preventDefault();
      submit(true);
    }
    if (
      event.target instanceof HTMLInputElement ||
      event.target instanceof HTMLTextAreaElement ||
      event.target instanceof HTMLSelectElement ||
      event.ctrlKey ||
      event.metaKey ||
      viewer
    )
      return;
    const value = event.key.toLowerCase();
    if (modes.some(mode => mode.key === value)) setTool(value);
  });
  useEffect(() => {
    const key = (event: KeyboardEvent) => onShortcut(event);
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, []);

  function begin(event: PointerEvent<SVGSVGElement>) {
    if (viewer || tool === "v") return;
    const start = point(event);
    if (tool === "e") {
      setMarks(old =>
        old.filter(mark => {
          const xs = mark.points.map(p => p.x);
          const ys = mark.points.map(p => p.y);
          return (
            start.x < Math.min(...xs) - 2 ||
            start.x > Math.max(...xs) + 2 ||
            start.y < Math.min(...ys) - 2 ||
            start.y > Math.max(...ys) + 2
          );
        })
      );
      return;
    }
    event.currentTarget.setPointerCapture(event.pointerId);
    const id = event.timeStamp;
    drag.current = id;
    setEditing(false);
    setMarks(old => [...old, { id, points: [start], region: tool === "r" }]);
  }
  function extend(event: PointerEvent<SVGSVGElement>) {
    const id = drag.current;
    if (id === null) return;
    const end = point(event);
    setMarks(old =>
      old.map(mark =>
        mark.id === id
          ? { ...mark, points: mark.region ? [mark.points[0]!, end] : [...mark.points, end] }
          : mark
      )
    );
  }
  function end() {
    drag.current = null;
    setEditing(true);
  }
  return {
    tool,
    setTool,
    selected,
    target,
    setTarget,
    comment,
    setComment,
    style,
    setStyle,
    expanded,
    setExpanded,
    phase,
    setPhase,
    marks,
    editing,
    setPending,
    missing,
    submit,
    select,
    begin,
    extend,
    end,
  };
}
