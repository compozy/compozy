// Scene helpers used by every composition of a Compozy launch film (HyperFrames).
// Paste this inside each scene's <script> (scenes are <template> files; external scripts are not loaded).
// Define `const AGENTS = { maestro: '<svg ...>', ... }` above it: inline blob SVGs with the second fill group
// classed "eyes" (see SKILL.md). Usage in a scene:
//   const tl = gsap.timeline({ paused: true, onUpdate: () => draw(tl.time()) });
//   const KEYS = [[-0.6, 1352, 848, 1], [1.5, 2380, 260, 2.6, 'inout'], ...]; // shared with the neighbouring scenes
//   function draw(t) { applyCam($('#win'), $('#win-fx'), KEYS, t); }  // #win: 2704×1696 box holding the <video>
//   wordsIn(tl, splitLine($('#line')), 0.1, 76);  // the line's HTML marks the gradient word with <em>
// CSS the helpers expect: .win { width:2704px; height:1696px; transform-origin:0 0 } .win-fx { filter: blur(calc(var(--b,0)*1px)) }
// .em { --g:0; color:transparent; background-clip:text; background-image: linear-gradient(45deg,
//   color-mix(in oklab, #1f87fc calc(var(--g)*100%), #ececec) 0%, color-mix(in oklab, #1df0d7 calc(var(--g)*100%), #ececec) 60%,
//   color-mix(in oklab, #b5faf6 calc(var(--g)*100%), #ececec) 100%) }
function fillAgents(scope) { scope.querySelectorAll('[data-agent]').forEach((el) => { el.innerHTML = AGENTS[el.dataset.agent]; }); }
// brand eases (packages/brand motion: out = cubic-bezier(.22,1,.36,1), inOut = cubic-bezier(.65,0,.35,1))
function bez(x1, y1, x2, y2) {
  const c = (a, b, u) => 3 * a * (1 - u) * (1 - u) * u + 3 * b * (1 - u) * u * u + u * u * u;
  return (p) => { if (p <= 0) return 0; if (p >= 1) return 1; let lo = 0, hi = 1, u = p;
    for (let n = 0; n < 30; n++) { u = (lo + hi) / 2; if (c(x1, x2, u) < p) lo = u; else hi = u; } return c(y1, y2, u); };
}
const OUT = bez(.22, 1, .36, 1), INOUT = bez(.65, 0, .35, 1);
// camera over the recording: keys [t, focusX, focusY, zoom, ease] in recording px (2704 × 1696); zoom 1 = window 1350 px wide
const K0 = 1350 / 2704, AX = 960, AY = 640;
function camAt(keys, t) {
  if (t <= keys[0][0]) return { fx: keys[0][1], fy: keys[0][2], z: keys[0][3] };
  for (let i = 1; i < keys.length; i++) {
    const a = keys[i - 1], b = keys[i];
    if (t <= b[0]) { const e = (b[4] === 'out' ? OUT : INOUT)((t - a[0]) / (b[0] - a[0]));
      return { fx: a[1] + (b[1] - a[1]) * e, fy: a[2] + (b[2] - a[2]) * e, z: Math.exp(Math.log(a[3]) + (Math.log(b[3]) - Math.log(a[3])) * e) }; }
  }
  const l = keys[keys.length - 1]; return { fx: l[1], fy: l[2], z: l[3] };
}
function applyCam(win, fx, keys, t) {
  const c = camAt(keys, t), k = K0 * c.z, c2 = camAt(keys, t + 1 / 30), k2 = K0 * c2.z;
  win.style.transform = `translate(${AX - k * c.fx}px, ${AY - k * c.fy}px) scale(${k})`;
  const v = Math.hypot((AX - k2 * c2.fx) - (AX - k * c.fx), (AY - k2 * c2.fy) - (AY - k * c.fy)) + Math.abs(Math.log(c2.z / c.z)) * 700;
  fx.style.setProperty('--b', Math.min(5, Math.max(0, (v - 8) * 0.09)).toFixed(2));
}
// headline words: 260 ms each, ease out, 80 ms stagger, 0.3 em rise; the <em> word lights 120 ms after the line settles
function splitLine(el) {
  const words = [], nodes = Array.from(el.childNodes); el.textContent = '';
  nodes.forEach((n) => {
    if (n.nodeType === 3) n.textContent.split(/(\s+)/).forEach((p) => {
      if (!p) return; if (/^\s+$/.test(p)) { el.appendChild(document.createTextNode(' ')); return; }
      const s = document.createElement('span'); s.className = 'w'; s.textContent = p; el.appendChild(s); words.push(s); });
    else { const s = document.createElement('span'); s.className = 'w em'; s.textContent = n.textContent; el.appendChild(s); words.push(s); }
  });
  return words;
}
function wordsIn(tl, words, t0, px) {
  words.forEach((w, i) => { gsap.set(w, { opacity: 0 }); tl.fromTo(w, { opacity: 0, y: px * 0.3 }, { opacity: 1, y: 0, duration: .26, ease: OUT, immediateRender: false }, t0 + i * .08); });
  const tEnd = t0 + (words.length - 1) * .08 + .26 + .12;
  words.filter((w) => w.classList.contains('em')).forEach((e) => tl.fromTo(e, { '--g': 0 }, { '--g': 1, duration: .12, ease: 'none', immediateRender: false }, tEnd));
  return tEnd + .12;
}
function wordsOut(tl, words, t0) { words.forEach((w, i) => tl.to(w, { opacity: 0, filter: 'blur(6px)', duration: .2, ease: 'power2.in' }, t0 + i * .03)); }
function riseIn(tl, el, t0, dy) { gsap.set(el, { opacity: 0, y: dy }); tl.to(el, { opacity: 1, y: 0, duration: .26, ease: OUT }, t0); }
