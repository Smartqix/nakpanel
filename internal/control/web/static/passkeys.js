(function () {
  "use strict";

  async function post(path, token, body) {
    const response = await fetch(path, {
      method: "POST", credentials: "same-origin", redirect: "error",
      headers: {
        "Accept": "application/json",
        "X-Nakpanel-CSRF": token,
        "Content-Type": typeof body === "string" ? "application/json" : "application/x-www-form-urlencoded"
      }, body
    });
    const result = await response.json().catch(() => ({}));
    if (!response.ok) {
      const fallback = response.status === 428 ? "Refresh this page and confirm your password again." :
        "Verification failed. Refresh the page and try again.";
      throw new Error(result.error || fallback);
    }
    return result;
  }

  document.addEventListener("click", async function (event) {
    const button = event.target.closest("[data-np-passkey] button");
    if (!button || button.disabled) return;
    const container = button.closest("[data-np-passkey]");
    const status = container.querySelector('[role="status"]');
    const label = container.querySelector('input[name="label"]');
    const enroll = !!label;
    const base = enroll ? "/account/passkeys/" : "/login/passkey/";
    const csrf = enroll ? document.querySelector('meta[name="nakpanel-csrf"]').content : container.dataset.npPasskey;
    if (enroll && !label.reportValidity()) return;
    button.disabled = true;
    status.hidden = false;
    status.textContent = "Follow the prompts on your device.";
    try {
      const api = window.PublicKeyCredential;
      if (!window.isSecureContext || !api?.parseCreationOptionsFromJSON || !api.parseRequestOptionsFromJSON || !api.prototype.toJSON) {
        throw new Error("Passkeys require a newer browser. You can sign in with your password.");
      }
      const options = await post(base + "begin", csrf, enroll ? new URLSearchParams({label: label.value}) : undefined);
      if (!container.isConnected) return;
      const credential = enroll ?
        await navigator.credentials.create({publicKey:api.parseCreationOptionsFromJSON(options.publicKey)}) :
        await navigator.credentials.get({publicKey:api.parseRequestOptionsFromJSON(options.publicKey)});
      if (!container.isConnected) return;
      const result = await post(base + "finish", csrf, JSON.stringify(credential.toJSON()));
      if (!container.isConnected) return;
      if (enroll && result.ok) {
        window.history.replaceState(window.history.state, "", "/account/2fa#passkeys");
        window.location.reload();
      } else if (["/dashboard", "/account/2fa", "/login/2fa"].includes(result.redirect)) {
        window.location.assign(result.redirect);
      } else {
        throw new Error("Could not verify the response. Reload this page and try again.");
      }
    } catch (error) {
      status.textContent = error.name === "InvalidStateError" ? "This passkey is already registered." :
        error.name === "NotAllowedError" ? "Passkey verification was cancelled or timed out. Try again." :
        error.name === "Error" ? error.message : "Passkey verification failed. Reload the page and try again.";
      button.disabled = false;
      button.focus();
    }
  });
})();
