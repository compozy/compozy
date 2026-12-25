const copy = document.querySelector("[data-copy]");
const diagnostic = document.querySelector("[data-diagnostic]");
if (copy && diagnostic) {
  copy.addEventListener("click", () => {
    void (async () => {
      try {
        await navigator.clipboard.writeText(diagnostic.textContent || "");
        copy.textContent = copy.getAttribute("data-success");
      } catch {
        copy.textContent = copy.getAttribute("data-error");
      }
    })();
  });
}
