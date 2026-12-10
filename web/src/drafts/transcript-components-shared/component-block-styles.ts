/**
 * Shared token-only CSS keyframes for `ComponentBlockView`:
 * - indeterminate progress glint (map §3.5)
 * - checkmark draw-in & resolved-record morph (map §3.8)
 * - `grid-template-rows` 0fr → 1fr table overflow expansion (map §3.4)
 * - streaming fence block rise + quiet caret (map §3.6)
 * - live value swap blur crossfade (map §3.7)
 *
 * Uses CompozyOS CSS tokens exclusively (zero hex literals) and halts motion under both
 * `prefers-reduced-motion: reduce` and `html[data-reduce-motion="true"]`.
 */
export const COMPONENT_BLOCK_CSS = /* css */ `
@keyframes tcb-glint {
  0% { transform: translateX(-100%); }
  100% { transform: translateX(260%); }
}
.tcb-indeterminate-track::after {
  content: "";
  position: absolute;
  inset-block: 0;
  left: 0;
  width: 38%;
  border-radius: 9999px;
  background: linear-gradient(
    90deg,
    transparent,
    color-mix(in srgb, var(--color-fg) 34%, transparent),
    transparent
  );
  animation: tcb-glint 2.2s var(--ease-out) infinite;
}
@keyframes tcb-check-draw {
  from { stroke-dashoffset: 1; }
  to { stroke-dashoffset: 0; }
}
.tcb-check-path {
  stroke-dasharray: 1;
  stroke-dashoffset: 0;
  animation: tcb-check-draw 320ms var(--ease-out) both;
}
@keyframes tcb-stream-rise {
  from {
    opacity: 0;
    transform: translateY(8px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
.tcb-stream-rise {
  animation: tcb-stream-rise 380ms var(--ease-out) both;
}
@keyframes tcb-caret-pulse {
  0%, 100% { opacity: 0.85; }
  50% { opacity: 0.2; }
}
.tcb-stream-caret {
  animation: tcb-caret-pulse 1.1s ease-in-out infinite;
}
@keyframes tcb-live-swap {
  from {
    opacity: 0.45;
    filter: blur(2px);
  }
  to {
    opacity: 1;
    filter: blur(0);
  }
}
.tcb-live-swap {
  animation: tcb-live-swap 240ms var(--ease-out) both;
}
@keyframes tcb-action-morph {
  from {
    opacity: 0;
    transform: translateY(3px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
.tcb-action-morph {
  animation: tcb-action-morph 240ms var(--ease-out) both;
}
.tcb-expand-grid {
  display: grid;
  grid-template-rows: 0fr;
  opacity: 0;
  transition: grid-template-rows 380ms var(--ease-out), opacity 240ms ease;
}
.tcb-expand-grid[data-open="true"] {
  grid-template-rows: 1fr;
  opacity: 1;
}
@media (prefers-reduced-motion: reduce) {
  .tcb-indeterminate-track::after { animation: none; left: 31%; }
  .tcb-check-path,
  .tcb-stream-rise,
  .tcb-stream-caret,
  .tcb-live-swap,
  .tcb-action-morph { animation: none; }
  .tcb-expand-grid { transition: none; }
}
html[data-reduce-motion="true"] .tcb-indeterminate-track::after {
  animation: none;
  left: 31%;
}
html[data-reduce-motion="true"] .tcb-check-path,
html[data-reduce-motion="true"] .tcb-stream-rise,
html[data-reduce-motion="true"] .tcb-stream-caret,
html[data-reduce-motion="true"] .tcb-live-swap,
html[data-reduce-motion="true"] .tcb-action-morph {
  animation: none;
}
html[data-reduce-motion="true"] .tcb-expand-grid {
  transition: none;
}
`;
