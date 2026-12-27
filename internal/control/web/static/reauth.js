/* The password step before a protected change to the server or your sign-in. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit;

  function statusOf(form) {
    var scope = form.closest(".np-settings-focus, dialog");
    return form.querySelector("[data-np-reauth-status]") || scope && scope.querySelector("[data-np-reauth-status]");
  }

  async function submit(form) {
    if (form.getAttribute("aria-busy") === "true") return;
    var signal = kit.lifetime(form), status = statusOf(form), body = new URLSearchParams(new FormData(form));
    function say(role, text) {
      if (!status) return;
      status.hidden = false;
      status.setAttribute("role", role);
      status.textContent = text;
    }
    kit.setFormBusy(form, true);
    say("status", "Checking your password…");
    try {
      // A wrong password answers 401, which the shared client takes for an
      // expired session.
      var response = await window.fetch(form.action, {method: "POST", body: body, credentials: "same-origin",
        headers: {Accept: "application/json", "X-Nakpanel-CSRF": kit.csrfToken()}});
      var payload = await response.json().catch(function () { return null; });
      if (signal.aborted) return;
      if (!response.ok || !payload || !payload.ok) throw new Error((payload && payload.error) || "Password verification failed");
      say("status", "Authentication refreshed for 10 minutes.");
      if (document.body.dataset.npRoute === "account-2fa") kit.refreshPage();
      var notice = document.querySelector("[data-np-service-operation]");
      if (notice) {
        notice.textContent = "Authentication refreshed for 10 minutes. Choose the service action to continue.";
        notice.setAttribute("role", "status");
      }
    } catch (error) {
      if (!signal.aborted) say("alert", error.message);
    } finally {
      kit.clearSensitiveInputs(form);
      kit.setFormBusy(form, false);
    }
  }

  document.addEventListener("submit", function (event) {
    var form = event.target.closest("[data-np-reauth-form]");
    if (!form) return;
    event.preventDefault();
    submit(form);
  });
})();
