// auth.js — drives the WebAuthn ceremonies for the login / setup / account pages
// via the vendored @simplewebauthn/browser, posting to the server's /auth endpoints.
(function () {
  "use strict";
  var S = window.SimpleWebAuthnBrowser;
  var errEl = document.getElementById("auth-error");

  function showErr(m) { if (errEl) errEl.textContent = m; }
  function clearErr() { if (errEl) errEl.textContent = ""; }
  function val(id) { var el = document.getElementById(id); return el ? el.value.trim() : ""; }
  function on(id, fn) { var el = document.getElementById(id); if (el) el.addEventListener("click", fn); }

  async function postJSON(url, body) {
    var res = await fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body || {}),
    });
    var data = null;
    try { data = await res.json(); } catch (e) {}
    if (!res.ok) throw new Error((data && data.error) || ("HTTP " + res.status));
    return data;
  }

  // Sign in with a passkey (usernameless / discoverable).
  on("btn-passkey", async function () {
    clearErr();
    try {
      var optionsJSON = await postJSON("/auth/login/begin", {});
      var assertion = await S.startAuthentication({ optionsJSON: optionsJSON });
      await postJSON("/auth/login/finish", assertion);
      location.href = "/";
    } catch (e) { showErr(e.message || "Passkey sign-in failed"); }
  });

  // Fallback: username + shared password.
  on("btn-password", async function () {
    clearErr();
    try {
      await postJSON("/auth/password", { username: val("pw-username"), password: val("pw-password") });
      location.href = "/";
    } catch (e) { showErr(e.message || "Sign-in failed"); }
  });

  // Set up this device: username + household password -> create a passkey.
  on("btn-setup", async function () {
    clearErr();
    try {
      var optionsJSON = await postJSON("/auth/register/begin", {
        username: val("su-username"), display: val("su-display"),
        password: val("su-password"), label: val("su-label"),
      });
      var reg = await S.startRegistration({ optionsJSON: optionsJSON });
      await postJSON("/auth/register/finish", reg);
      location.href = "/";
    } catch (e) { showErr(e.message || "Setup failed"); }
  });

  // Account: add a passkey to the logged-in user.
  on("btn-add", async function () {
    clearErr();
    try {
      var label = prompt("Name this device (optional):") || "";
      var optionsJSON = await postJSON("/account/passkey/begin", { label: label });
      var reg = await S.startRegistration({ optionsJSON: optionsJSON });
      await postJSON("/auth/register/finish", reg);
      location.reload();
    } catch (e) { showErr(e.message || "Could not add passkey"); }
  });

  // Account: log out.
  on("btn-logout", async function () {
    try { await postJSON("/auth/logout", {}); } catch (e) {}
    location.href = "/login";
  });

  // Account: delete a passkey.
  document.querySelectorAll(".passkey-del").forEach(function (b) {
    b.addEventListener("click", async function () {
      clearErr();
      try {
        var res = await fetch("/account/passkey/" + b.dataset.id, { method: "DELETE" });
        if (!res.ok) throw new Error("Delete failed");
        location.reload();
      } catch (e) { showErr(e.message); }
    });
  });
})();
