package browser

// The page receives the result of its original Clipboard API call. Only successful
// plain-text writes reach the isolated listener, which never reads the clipboard.
const clipboardWrites = `if (window === top && window.Clipboard) {
  const deliver = text => {
    if (typeof text === "string" && text && navigator.userActivation.isActive)
      window.dispatchEvent(new CustomEvent("compozy:clipboard", {detail:text}));
  };
  for (const name of ["writeText", "write"]) {
    const original = Clipboard.prototype[name];
    if (typeof original !== "function") continue;
    Clipboard.prototype[name] = function(...args) {
      const result = Reflect.apply(original, this, args);
      if (navigator.userActivation.isActive) {
        result.then(async () => {
          if (name === "writeText") return deliver(args[0]);
          const item = args[0]?.find(item => item.types.includes("text/plain"));
          if (item) deliver(await (await item.getType("text/plain")).text());
        }).catch(() => {});
      }
      return result;
    };
  }
}`

// The isolated world verifies user activation. The daemon verifies the operator,
// the focused document, its Vault state and the one-use gesture before delivery.
const copyGestures = `if (window === top) {
  const limit = %d;
  function sendText(text) {
    if (!navigator.userActivation.isActive || typeof text !== "string" || !text) return;
    const bytes = new TextEncoder().encode(text.slice(0, limit + 1));
    if (bytes.length > limit) {
      compozyPageEvent(JSON.stringify({type:"clipboard",overflow:true}));
      return;
    }
    let binary = "";
    for (let i = 0; i < bytes.length; i += 8192)
      binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
    compozyPageEvent(JSON.stringify({type:"clipboard",encoded:btoa(binary)}));
  }
  addEventListener("compozy:clipboard", event => sendText(event.detail));
  function selection(event) {
    if (!event.isTrusted || !navigator.userActivation.isActive) return;
    let field = document.activeElement;
    while (field?.shadowRoot?.activeElement) field = field.shadowRoot.activeElement;
    if (field instanceof HTMLInputElement && field.type === "password") return;
    if (event.defaultPrevented) return sendText(event.clipboardData?.getData("text/plain"));
    if (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement) {
      if (field.selectionStart === null || field.selectionEnd === null) return;
      sendText(field.value.slice(field.selectionStart, field.selectionEnd));
    } else {
      sendText(getSelection()?.toString());
    }
  }
  addEventListener("copy", selection);
  addEventListener("cut", selection);
}`
