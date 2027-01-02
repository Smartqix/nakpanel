/* Tools & Settings: firewall, bans and malware scans. Needs server.js. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var askConfirmation = kit.askConfirmation, claim = kit.claim, csrfToken = kit.csrfToken, lifetime = kit.lifetime,
    mountEach = kit.mountEach, replaceTableWithMessage = kit.replaceTableWithMessage;
  var pollServerOperation = ui.server.poll;

  function loadServerSecurity() {
    var state = document.querySelector("[data-np-security-state]");
    if (!state || !window.fetch) return;
    var pageSignal = lifetime(state);
    fetch("/tools-settings/security/status", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok || !payload.policy) throw new Error(payload.error || "Security inspection is unavailable");
        return payload;
      });
    }).then(function (payload) {
      if (pageSignal.aborted) return;
      var policy = payload.policy;
      var capabilities = payload.capabilities || {};
      var firewall = policy.firewall || {};
      var ssh = policy.ssh || {};
      var fail2ban = policy.fail2ban || {};
      state.textContent = firewall.enabled === false ? "Managed firewall off" :
        firewall.enabled ? (capabilities.firewall_mutation ? "Managed firewall on" : "Firewall on · Read only") : "Firewall status unknown";
      state.className = "np-pill " + (firewall.enabled ? "np-pill-ok" : "np-pill-pend");
      var controls = document.querySelector("[data-np-security-controls]");
      if (controls) controls.hidden = !capabilities.fail2ban_mutation;
      var smtpWarning = document.querySelector("[data-np-security-smtp-warning]");
      if (smtpWarning) smtpWarning.hidden = !!payload.smtp_configured;
      var firewallCopy = document.querySelector("[data-np-security-firewall]");
      var inboundCopy = document.querySelector("[data-np-security-inbound]");
      var fail2banCopy = document.querySelector("[data-np-security-fail2ban]");
      var sshCopy = document.querySelector("[data-np-security-ssh]");
      var tlsCopy = document.querySelector("[data-np-security-tls]");
      if (firewallCopy) firewallCopy.textContent = firewall.enabled ? ((firewall.rules || []).length + " managed rules") :
        firewall.enabled === false ? "Not enabled" : "Unknown";
      if (inboundCopy) inboundCopy.textContent = firewall.default_inbound || "Unknown";
      if (fail2banCopy) fail2banCopy.textContent = fail2ban.enabled ? "Fail2ban enabled" : "Fail2ban disabled";
      if (sshCopy) sshCopy.textContent = ssh.port || "Unknown";
      function sshState(name, enabled) {
        var element = document.querySelector("[data-np-security-" + name + "]");
        if (element) element.textContent = typeof enabled !== "boolean" ? "Unknown" : (enabled ? "Enabled" : "Disabled");
      }
      sshState("root", ssh.permit_root_login);
      sshState("password", ssh.password_authentication);
      sshState("key", ssh.public_key_authentication);
      if (tlsCopy) tlsCopy.textContent = policy.tls && policy.tls.profile ? policy.tls.profile : "Unknown";
      loadSecurityBans();
    }).catch(function () {
      if (pageSignal.aborted) return;
      var bans = document.querySelector("[data-np-security-bans]");
      if (bans) replaceTableWithMessage(bans, 3, "Jail status is unavailable.");
      var fail2ban = document.querySelector("[data-np-security-fail2ban]");
      if (fail2ban) fail2ban.textContent = "Unknown";
      state.textContent = "unavailable";
      state.className = "np-pill np-pill-fail";
    });
  }

  async function securityAction(url, body, successMessage, confirmMessage) {
    var pageSignal = lifetime(document.querySelector('#main-content'));
    if (confirmMessage && !await askConfirmation(confirmMessage, document.activeElement)) return;
    if (pageSignal.aborted) return;
    var status = document.querySelector("[data-np-security-action-state]");
    fetch(url, {
      method: "POST",
      signal: pageSignal,
      credentials: "same-origin",
      headers: {
        "Accept": "application/json",
        "Content-Type": "application/json",
        "X-Nakpanel-CSRF": csrfToken()
      },
      body: JSON.stringify(body || {})
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (response.status === 428) throw Object.assign(new Error("Recent authentication required"), {status: 428});
        if (!response.ok || !payload.ok) throw new Error(payload.error || "The security action failed.");
        return payload;
      });
    }).then(function (payload) {
      if (pageSignal.aborted) return;
      if (status) { status.setAttribute("role", "status"); status.textContent = successMessage || "Done."; status.hidden = false; }
      if (payload.operation_id && url === "/tools-settings/security/fail2ban") {
        pollServerOperation(payload.operation_id, status, loadServerSecurity);
      } else if (payload.operation_id) {
        trackSecurityOperation(payload.operation_id);
      } else {
        if (body && body.operation_id) document.querySelector("[data-np-security-op-form]").hidden = true;
        loadSecurityBans();
      }
    }).catch(function (err) {
      if (pageSignal.aborted) return;
      if (err && err.status === 428) {
        var authorization = document.querySelector("[data-np-security-controls] details");
        if (authorization) {
          authorization.open = true;
          authorization.querySelector("input").focus();
          err.message = "Confirm your administrator password, then choose the action again.";
        }
      }
      if (status) { status.setAttribute("role", "alert"); status.textContent = err && err.message ? err.message : "The security action failed."; status.hidden = false; }
    });
  }

  function trackSecurityOperation(operationID) {
    var form = document.querySelector("[data-np-security-op-form]");
    var copy = document.querySelector("[data-np-security-op-copy]");
    if (!form) return;
    form.hidden = false;
    var input = form.querySelector('input[name="operation_id"]');
    if (input) input.value = operationID;
    if (copy) copy.textContent = "Staged firewall operation " + operationID + " is awaiting confirmation. Unconfirmed changes auto-revert at the agent's rollback deadline.";
  }

  function loadSecurityBans() {
    var target = document.querySelector("[data-np-security-bans]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    fetch("/tools-settings/security/bans", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok) throw new Error(payload.error || "Ban list unavailable");
        return payload.bans || {};
      });
    }).then(function (bans) {
      if (pageSignal.aborted) return;
      target.replaceChildren();
      if (!bans.running) {
        replaceTableWithMessage(target, 3, "Fail2ban is not running on this server.");
        return;
      }
      var jails = bans.jails || [];
      if (!jails.length) {
        replaceTableWithMessage(target, 3, "Fail2ban is running with no managed jails yet.");
        return;
      }
      jails.forEach(function (jail) {
        var row = document.createElement("tr");
        var name = document.createElement("td");
        name.dataset.label = "Jail";
        name.textContent = jail.jail;
        row.appendChild(name);
        var list = document.createElement("td");
        list.dataset.label = "Banned addresses";
        list.textContent = (jail.banned || []).join(", ") || "None";
        row.appendChild(list);
        var actions = document.createElement("td");
        actions.dataset.label = "Actions";
        var controls = document.querySelector("[data-np-security-controls]");
        var addresses = controls && !controls.hidden ? (jail.banned || []) : [];
        if (!addresses.length) actions.textContent = "—";
        addresses.forEach(function (address) {
          var unban = document.createElement("button");
          unban.type = "button";
          unban.className = "np-btn np-btn-secondary";
          unban.textContent = "Unban " + address;
          unban.addEventListener("click", function () {
            securityAction("/tools-settings/security/bans/unban", {jail_id: jail.jail, address: address}, address + " unbanned.", "Unban " + address + " from " + jail.jail + "?");
          });
          actions.appendChild(unban);
        });
        row.appendChild(actions);
        target.appendChild(row);
      });
    }).catch(function () {
      if (pageSignal.aborted) return;
      replaceTableWithMessage(target, 3, "Jail status is unavailable.");
    });
  }

  function bindSecurityControls(root) {
    var fail2banButton = root.querySelector("[data-np-security-fail2ban-defaults]");
    if (fail2banButton && claim(fail2banButton, "bindSecurityControls")) {
      fail2banButton.addEventListener("click", function () {
        securityAction("/tools-settings/security/fail2ban", {
          policy: {
            enabled: true,
            jails: [
              {id: "sshd", enabled: true, ban_time_seconds: 3600, find_time_seconds: 600, max_retry: 5},
              {id: "nakpanel-login", enabled: true, ban_time_seconds: 3600, find_time_seconds: 600, max_retry: 5}
            ]
          }
        }, "Applying the Fail2ban policy.", "Apply the default Fail2ban policy? SSH and panel logins will trigger a one-hour ban after five failures in ten minutes.");
      });
    }
    var confirmButton = root.querySelector("[data-np-security-op-confirm]");
    if (confirmButton && claim(confirmButton, "bindSecurityControls")) {
      confirmButton.addEventListener("click", function () {
        var input = root.querySelector('[data-np-security-op-form] input[name="operation_id"]');
        if (input && input.value) securityAction("/tools-settings/security/firewall/confirm", {operation_id: input.value}, "Firewall change confirmed.", "Confirm this firewall change and cancel automatic rollback?");
      });
    }
    var revertButton = root.querySelector("[data-np-security-op-revert]");
    if (revertButton && claim(revertButton, "bindSecurityControls")) {
      revertButton.addEventListener("click", function () {
        var input = root.querySelector('[data-np-security-op-form] input[name="operation_id"]');
        if (input && input.value) securityAction("/tools-settings/security/firewall/revert", {operation_id: input.value}, "Firewall change reverted.", "Revert this firewall change now?");
      });
    }
  }

  kit.start(function (root) {
    mountEach("[data-np-security-state]", root, function () { loadServerSecurity(); });
    bindSecurityControls(root);
  });
})();
