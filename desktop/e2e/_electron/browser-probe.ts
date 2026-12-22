import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { inflateSync } from "node:zlib";

const bandCells = 32;
const nonceBits = 8;
const tickBits = bandCells - nonceBits;

/** One report that a probe page sends about its own state. */
export interface ProbeBeat {
  readonly receivedAt: number;
  readonly frames: number;
  readonly timers: number;
  readonly nonce: number;
  readonly visibility: DocumentVisibilityState;
  readonly focused: boolean;
  readonly width: number;
  readonly height: number;
  readonly value: string;
  readonly clicks: number;
  readonly enters: number;
  /** The answers that the page received from its dialogs. */
  readonly answers: readonly string[];
  /** Identifies the document. It changes only if the page loads again. */
  readonly document: number;
}

export interface ProbeServer {
  readonly origin: string;
  url(name: string, options?: { readonly hostile?: boolean }): string;
  beats(name: string): readonly ProbeBeat[];
  latest(name: string): ProbeBeat | undefined;
  shell(seq: number): unknown;
  /** Sets the number that the page paints after its next report. */
  paint(name: string, nonce: number): void;
  close(): void;
}

function probePage(name: string, hostile: boolean): string {
  return `<!doctype html><html><head><title>Probe ${name}</title><style>
    body{margin:0;background:#fff;font:16px sans-serif}
    #band{display:flex;height:64px}#band i{flex:1}
    #spin{width:40px;height:40px;background:#09f;will-change:transform}
  </style></head><body>
  <div id="band">${"<i></i>".repeat(bandCells)}</div>
  <input id="field" ${hostile ? "autofocus" : ""}><button id="press">Press</button>
  <button id="alert">Alert</button><button id="popup">Popup</button>
  <button id="confirm">Confirm</button><button id="prompt">Prompt</button><button id="unload">Unload</button>
  <button id="print">Print</button><select id="select"><option>One<option>Two</select>
  <a id="blank" target="_blank" href="/page/${name}-blank">Blank</a>
  <p id="count">clicks:0</p><div id="spin"></div>
  <script>
    const cells=[...document.querySelectorAll("#band i")],field=document.getElementById("field");
    let frames=0,timers=0,nonce=0,clicks=0,enters=0;const answers=[];const documentID=performance.timeOrigin;
    const bits=(value,count)=>Array.from({length:count},(_,i)=>(value>>>(count-1-i))&1);
    function paint(){
      const tick=Math.floor(Date.now()/100)%(2**${tickBits});
      [...bits(nonce,${nonceBits}),...bits(tick,${tickBits})].forEach((bit,i)=>{cells[i].style.background=bit?"#000":"#fff"});
    }
    (function frame(){frames++;document.getElementById("spin").style.transform="rotate("+frames+"deg)";requestAnimationFrame(frame)})();
    setInterval(()=>{timers++;paint()},50);
    document.getElementById("press").onclick=()=>{document.getElementById("count").textContent="clicks:"+ ++clicks};
    addEventListener("keydown",event=>{if(event.isTrusted&&event.key==="Enter")enters++});
    document.getElementById("alert").onclick=()=>setTimeout(()=>answers.push("alert:"+alert("probe")),0);
    document.getElementById("confirm").onclick=()=>setTimeout(()=>answers.push("confirm:"+confirm("probe")),0);
    document.getElementById("prompt").onclick=()=>setTimeout(()=>answers.push("prompt:"+prompt("probe","default")),0);
    document.getElementById("unload").onclick=()=>addEventListener("beforeunload",event=>event.preventDefault());
    document.getElementById("print").onclick=()=>setTimeout(()=>print(),0);
    document.getElementById("popup").onclick=()=>window.open("/page/${name}-popup","probe-popup","width=300,height=200");
    ${hostile ? "setInterval(()=>{window.focus();field.focus()},100);" : ""}
    ${name.startsWith("g5") ? "field.value='state-'+Math.random().toString(36).slice(2);" : ""}
    let sending=false;
    setInterval(async()=>{
      if(sending)return;sending=true;
      try{
        const reply=await fetch("/beat/${name}",{method:"POST",body:JSON.stringify({frames,timers,nonce,visibility:document.visibilityState,focused:document.hasFocus(),width:innerWidth,height:innerHeight,value:field.value,clicks,enters,answers,document:documentID})});
        nonce=(await reply.json()).nonce;paint();
      }catch{}finally{sending=false}
    },200);
  </script></body></html>`;
}

/** Serves pages that report their own frames, timers, focus and input. */
export async function startProbeServer(): Promise<ProbeServer> {
  const beats = new Map<string, ProbeBeat[]>();
  const nonces = new Map<string, number>();
  const shell = new Map<number, unknown>();
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://probe");
    const [, kind, name = ""] = url.pathname.split("/");
    if (kind === "beat" && request.method === "POST") {
      let body = "";
      request.setEncoding("utf8");
      request.on("data", (chunk: string) => {
        body += chunk;
      });
      request.on("end", () => {
        const beat = JSON.parse(body) as Omit<ProbeBeat, "receivedAt">;
        const list = beats.get(name) ?? [];
        list.push({ ...beat, receivedAt: Date.now() });
        beats.set(name, list);
        response.writeHead(200, { "Content-Type": "application/json" });
        response.end(JSON.stringify({ nonce: nonces.get(name) ?? 0 }));
      });
      return;
    }
    if (kind === "shell") {
      let body = "";
      request.setEncoding("utf8");
      request.on("data", (chunk: string) => (body += chunk));
      request.on("end", () => {
        const { seq, result } = JSON.parse(body) as { seq: number; result: unknown };
        shell.set(seq, result);
        response.writeHead(204).end();
      });
      return;
    }
    if (kind !== "page") {
      response.writeHead(404).end();
      return;
    }
    response.writeHead(200, { "Content-Type": "text/html", "Cache-Control": "no-store" });
    response.end(probePage(name, url.searchParams.has("hostile")));
  });
  await new Promise<void>((resolveListen, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolveListen);
  });
  const origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  return {
    origin,
    url: (name, options) => `${origin}/page/${name}${options?.hostile ? "?hostile" : ""}`,
    beats: name => beats.get(name) ?? [],
    shell: seq => shell.get(seq),
    latest: name => beats.get(name)?.at(-1),
    paint: (name, nonce) => {
      nonces.set(name, nonce % 2 ** nonceBits);
    },
    close: () => {
      server.closeAllConnections();
      server.close();
    },
  };
}

interface PixelRow {
  readonly width: number;
  readonly channels: number;
  readonly pixels: Uint8Array;
}

/** Decodes a non-interlaced 8-bit RGB or RGBA PNG down to one row. */
function pngRow(png: Buffer, fraction: number): PixelRow {
  let width = 0;
  let height = 0;
  let channels = 0;
  const data: Buffer[] = [];
  for (let offset = 8; offset < png.length;) {
    const length = png.readUInt32BE(offset);
    const type = png.toString("latin1", offset + 4, offset + 8);
    const body = png.subarray(offset + 8, offset + 8 + length);
    if (type === "IHDR") {
      width = body.readUInt32BE(0);
      height = body.readUInt32BE(4);
      channels = body[9] === 6 ? 4 : 3;
      if (body[8] !== 8 || (body[9] !== 2 && body[9] !== 6) || body[12] !== 0)
        throw new Error("The probe supports only 8-bit RGB and RGBA images.");
    }
    if (type === "IDAT") data.push(body);
    offset += length + 12;
  }
  const raw = inflateSync(Buffer.concat(data));
  const stride = width * channels;
  const target = Math.min(height - 1, Math.floor(width * fraction));
  let previous = new Uint8Array(stride);
  for (let y = 0; y <= target; y++) {
    const start = y * (stride + 1);
    const filter = raw[start];
    const row = new Uint8Array(raw.subarray(start + 1, start + 1 + stride));
    for (let x = 0; x < stride; x++) {
      const left = x >= channels ? row[x - channels]! : 0;
      const up = previous[x]!;
      const corner = x >= channels ? previous[x - channels]! : 0;
      let predictor = 0;
      if (filter === 1) predictor = left;
      else if (filter === 2) predictor = up;
      else if (filter === 3) predictor = (left + up) >> 1;
      else if (filter === 4) {
        const estimate = left + up - corner;
        const a = Math.abs(estimate - left);
        const b = Math.abs(estimate - up);
        const c = Math.abs(estimate - corner);
        predictor = a <= b && a <= c ? left : b <= c ? up : corner;
      }
      row[x] = (row[x]! + predictor) & 255;
    }
    previous = row;
  }
  return { width, channels, pixels: previous };
}

export interface PaintedProbe {
  readonly nonce: number;
  /** Age in milliseconds of the painted time at `now`, to 100 ms. */
  readonly ageMs: number;
}

/** Reads the number and the time that a probe page painted into a screenshot. */
export function readProbeImage(png: Buffer, now: number): PaintedProbe {
  // The band is 64 CSS pixels high. Any page of 320 CSS pixels or more has it at 1% of its width.
  const { width, channels, pixels } = pngRow(png, 0.01);
  const bits = Array.from({ length: bandCells }, (_, cell) => {
    const x = Math.floor(((cell + 0.5) * width) / bandCells) * channels;
    const level = pixels[x]!;
    if (level > 60 && level < 195) throw new Error("The screenshot does not show the probe band.");
    return level < 128 ? 1 : 0;
  });
  const number = (values: number[]) => values.reduce((total, bit) => total * 2 + bit, 0);
  const range = 2 ** tickBits;
  const age = (Math.floor(now / 100) % range) - number(bits.slice(nonceBits));
  return {
    nonce: number(bits.slice(0, nonceBits)),
    ageMs: (((age + range / 2 + range) % range) - range / 2) * 100,
  };
}
