// Reveal/copy for the API token on /settings. The token ships in a data
// attribute so it is never in the DOM text until asked for.
(() => {
  const el = document.getElementById("api-token");
  if (!el) return;
  const secret = el.dataset.secret || "";
  const reveal = document.getElementById("btn-reveal");
  const copy = document.getElementById("btn-copy");
  let shown = false;

  reveal?.addEventListener("click", () => {
    shown = !shown;
    el.textContent = shown ? secret : "••••••••••••••••";
    reveal.textContent = shown ? "Hide" : "Reveal";
  });

  copy?.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(secret);
      copy.textContent = "Copied";
    } catch {
      // Clipboard needs a secure context; falling back to reveal is enough.
      copy.textContent = "Copy failed";
    }
    setTimeout(() => { copy.textContent = "Copy"; }, 1500);
  });
})();
