/* Throwaway gate probe. Commands arrive as a static file. Results leave through a guest page. */
(() => {
  const events = [];
  const outbox = [];
  let latencies = [];
  let keys = 0;
  let longTasks = 0;
  let last = 0;
  const name = node =>
    node instanceof Element
      ? node.tagName.toLowerCase() + "." + (node.getAttribute("data-testid") || node.id || "")
      : "window";
  const note = (kind, detail) => events.push({ at: Date.now(), kind, detail });
  for (const type of ["focusin", "focusout"])
    document.addEventListener(type, event => note(type, name(event.target)), true);
  // A trusted pointer or key event here shows input that did not reach the page.
  for (const type of ["mousedown", "click"])
    document.addEventListener(
      type,
      event =>
        event.isTrusted &&
        note("pointer-" + type, name(event.target) + "@" + event.clientX + "," + event.clientY),
      true
    );
  for (const type of ["blur", "focus"])
    window.addEventListener(type, event => event.target === window && note("window-" + type, ""));
  document.addEventListener("visibilitychange", () => note("visibility", document.visibilityState));
  document.addEventListener(
    "keydown",
    event => {
      keys++;
      const start = event.timeStamp;
      requestAnimationFrame(() => {
        const channel = new MessageChannel();
        channel.port1.onmessage = () => latencies.push(performance.now() - start);
        channel.port2.postMessage(0);
      });
    },
    true
  );
  try {
    new PerformanceObserver(list => (longTasks += list.getEntries().length)).observe({
      entryTypes: ["longtask"],
    });
  } catch {}
  const composer = () =>
    document.querySelector(
      '[data-testid="composer-input"] [contenteditable="true"], [data-testid="composer-input"][contenteditable="true"]'
    );
  const box = node => {
    if (!node) return null;
    const r = node.getBoundingClientRect();
    return [r.left, r.top, r.width, r.height].map(Math.round);
  };
  const state = () => ({
    href: location.pathname + location.search,
    visibility: document.visibilityState,
    focused: document.hasFocus(),
    active: name(document.activeElement),
    inComposer: !!composer()?.contains(document.activeElement),
    composer: composer() ? composer().innerText.replace(/\n$/, "") : null,
    browserWindows: document.querySelectorAll('[data-slot="os-window-surface"][data-app="browser"]')
      .length,
    browserShown: document.querySelectorAll(
      '[data-slot="os-window-surface"][data-app="browser"][data-shown]'
    ).length,
    windows: [...document.querySelectorAll('[data-slot="os-window-surface"]')].map(
      node => node.dataset.app + (node.hasAttribute("data-shown") ? "*" : "")
    ),
    guests: [...document.querySelectorAll("[data-browser-guest]")].map(node => ({
      id: node.dataset.browserGuest,
      box: box(node),
      inert: node.inert,
      opacity: node.style.opacity,
      zIndex: node.style.zIndex,
      webview: node.querySelector("webview") ? node.querySelector("webview").clientWidth : null,
    })),
    text: document.body.innerText.slice(0, 400),
    keys,
    longTasks,
    dpr: devicePixelRatio,
    viewport: [innerWidth, innerHeight],
  });
  const actions = {
    state,
    focus: () => {
      composer()?.focus();
      return state();
    },
    click: ({ selector }) => {
      const node = document.querySelector(selector);
      if (!node) return { missing: selector };
      for (const type of ["pointerdown", "mousedown", "pointerup", "mouseup", "click"])
        node.dispatchEvent(
          new (type.startsWith("pointer") ? PointerEvent : MouseEvent)(type, {
            bubbles: true,
            cancelable: true,
            button: 0,
            pointerId: 1,
            pointerType: "mouse",
            isPrimary: true,
          })
        );
      return state();
    },
    // The router listens to pushState, so this shows a page without a new document.
    go: ({ path }) => {
      history.pushState({}, "", path);
      return { path };
    },
    address: () => {
      const input = document.querySelector(
        '[data-slot="os-window-surface"][data-app="browser"][data-shown] input'
      );
      input?.focus();
      return {
        ...state(),
        address: input?.value ?? null,
        focusedAddress: !!input && document.activeElement === input,
      };
    },
    find: ({ text }) => ({
      found: [...document.querySelectorAll("input,textarea,[contenteditable=true],p,span,div")]
        .filter(node => (node.value ?? node.textContent ?? "").includes(text))
        .slice(-2)
        .map(name),
    }),
    blur: () => {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
      return state();
    },
    reset: () => {
      events.length = 0;
      latencies = [];
      keys = 0;
      longTasks = 0;
      return state();
    },
    collect: () => ({ ...state(), events: events.slice(), latencies: latencies.slice() }),
  };
  actions.dialog = () => {
    const node = document.querySelector('[data-slot="dialog-content"]');
    return {
      open: !!node,
      hasFocus: !!node?.contains(document.activeElement),
      text: node?.innerText.slice(0, 200),
      buttons: [...(node?.querySelectorAll("button") ?? [])].map(button => ({
        type: button.type,
        text: button.innerText,
        box: box(button),
      })),
      ...state(),
    };
  };
  setInterval(async () => {
    try {
      const reply = await fetch("/gate/cmd.json?" + Date.now(), { cache: "no-store" });
      if (!reply.ok) return;
      const command = await reply.json();
      if (command.seq <= last) return;
      last = command.seq;
      let result;
      try {
        result = actions[command.op](command);
      } catch (error) {
        result = { error: String(error) };
      }
      outbox.push({ seq: command.seq, result });
    } catch {}
  }, 100);
  let drained = false;
  window.__gateDrain = () => {
    drained = true;
    const surface = document.querySelector(
      '[data-slot="os-window-surface"][data-app="browser"][data-shown]'
    );
    const slot = surface?.querySelector("[data-scroll-owner].size-full");
    // A native page draws above web content, so a dialog of the shell needs the page out of the way.
    if (document.querySelector('[data-slot="dialog-content"]'))
      return { items: outbox.splice(0), slot: undefined };
    const id = /^\/browser\/([^/]+)/.exec(location.pathname)?.[1] ?? window.__gatePage;
    window.__gatePage = id;
    const r = slot?.getBoundingClientRect();
    return {
      items: outbox.splice(0),
      slot:
        id && r?.width && r.height
          ? {
              id,
              x: Math.round(r.left),
              y: Math.round(r.top),
              width: Math.round(r.width),
              height: Math.round(r.height),
            }
          : undefined,
    };
  };
  let sending = false;
  setInterval(async () => {
    if (drained || sending || !outbox.length) return;
    sending = true;
    const views = [...document.querySelectorAll("webview")];
    views.sort((a, b) => Number(b.src.includes("channel")) - Number(a.src.includes("channel")));
    for (const view of views) {
      try {
        const body = JSON.stringify(outbox[0]);
        const sent = await Promise.race([
          view.executeJavaScript(
            `fetch("/shell",{method:"POST",body:${JSON.stringify(body)}}).then(()=>true,()=>false)`
          ),
          new Promise(done => setTimeout(done, 3000, false)),
        ]);
        if (sent) {
          outbox.shift();
          break;
        }
      } catch {}
    }
    sending = false;
  }, 50);
})();
