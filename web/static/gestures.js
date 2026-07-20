// gestures.js — scroll-safe tap for SpeisePlan rows, plus a green stage flash.
//
// Rows fire their action via native Datastar `data-on:click`. This script only
// guarantees that a *scroll* never counts as a tap: if the pointer moved more
// than 8px before the click, the row-body click is suppressed. Inner buttons
// (book, ×, day chip, day cells) are never touched.
(function () {
  "use strict";

  var SLOP = 8;
  var downX = null, downY = null, moved = 0;

  document.addEventListener("pointerdown", function (e) {
    downX = e.clientX; downY = e.clientY; moved = 0;
  }, true);

  document.addEventListener("pointermove", function (e) {
    if (downX === null) return;
    moved = Math.max(moved, Math.hypot(e.clientX - downX, e.clientY - downY));
  }, true);

  // A scroll takeover cancels the pointer; treat as "moved" so no tap fires.
  document.addEventListener("pointercancel", function () { moved = 9999; }, true);

  // Capture-phase guard: drop a row-body click that was really a scroll/drag.
  document.addEventListener("click", function (e) {
    var inner = e.target.closest(".row-inner");
    if (!inner) return;
    if (e.target.closest("button")) return; // inner buttons always work
    if (moved > SLOP) {
      e.preventDefault();
      e.stopImmediatePropagation();
    }
  }, true);

  // Bubble-phase: green flash on a real library-row tap. Skipped automatically
  // when the guard above suppressed the click.
  document.addEventListener("click", function (e) {
    var inner = e.target.closest(".library-row .row-inner");
    if (!inner || e.target.closest("button")) return;
    var f = document.createElement("div");
    f.className = "row-flash";
    inner.appendChild(f);
    setTimeout(function () { f.remove(); }, 330);
  });
})();
