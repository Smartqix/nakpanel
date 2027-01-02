(function () {
  "use strict";
  function wordPressError(value) {
    return value.lifecycle === "active" && value.enabled && !value.unlimited && Number(value.limit) === 0
      ? "WordPress Toolkit needs a positive installation limit or Unlimited." : "";
  }
  // Advisory only. The server validates the submitted plan and the runtime.
  function requirements(access, limits, filter) {
    var messages = [];
    if (access.wordpress_toolkit) {
      if (!access.hosting_enabled || !limits.max_sites) messages.push("Enable web hosting and allow at least one website for WordPress.");
      if (!limits.max_databases || !limits.max_database_users) messages.push("Allow at least one database and one database user in Resources for WordPress.");
    }
    if ((access.wordpress_auto_updates || access.wordpress_multisite) && (!access.wordpress_toolkit || !access.backups)) {
      messages.push("Enable WordPress Toolkit and backups for automatic updates or network management.");
    }
    if (access.wordpress_auto_updates) {
      if (!access.staging) messages.push("Enable Staging workflows under Application hosting to verify automatic WordPress updates.");
      if (!limits.max_backups || !limits.backup_storage_mb) messages.push("Allow backup slots and storage in Resources for automatic WordPress updates.");
    }
    if (access.incremental_backups && !access.backups) messages.push("Enable backups for incremental recovery.");
    if (access.postgresql && (!limits.max_databases || !limits.max_database_users)) {
      messages.push("Set Databases and Database users above zero or Unlimited in Resources for PostgreSQL.");
    }
    if (access.nodejs || access.python) {
      if (!access.hosting_enabled) messages.push("Enable web hosting for Node.js or Python.");
      if (!limits.cpu_percent || (limits.memory_limit_mb !== -1 && !(limits.memory_limit_mb >= 64)) ||
          (limits.max_tasks !== -1 && !(limits.max_tasks >= 8))) {
        messages.push("In Resources, allow CPU, at least 64 MB of memory and 8 processes, or choose Unlimited.");
      }
    }
    if (access.wildcard_tls && !access.tls) messages.push("Enable SSL/TLS certificates for wildcard certificates.");
    if (access.dnssec && !access.dns) messages.push("Enable DNS zone management for DNSSEC signing.");
    if (filter === "waf" && !access.waf) messages.push("Allow the ModSecurity firewall in Services or change the request filter in Advanced.");
    return messages;
  }
  function readRequirements(form) {
    var access = {}, limits = {};
    form.querySelectorAll('input[type="checkbox"][name]').forEach(function (field) {
      access[field.name.replace(/^allow_/, "")] = field.checked;
    });
    ["max_sites", "max_backups", "backup_storage_mb", "max_databases", "max_database_users", "cpu_percent", "memory_limit_mb", "max_tasks"].forEach(function (name) {
      var field = form.elements.namedItem(name);
      var unit = form.elements.namedItem(name + "_unit");
      var scale = unit && {GB:1024, TB:1048576}[unit.value] || 1;
      limits[name] = access[name + "_unlimited"] ? -1 : Number(field && field.value) * scale;
    });
    var filter = form.elements.namedItem("web_request_filter");
    return requirements(access, limits, filter && filter.value);
  }
  function summary(value) {
    var parts = [];
    [["synced", "updated"], ["pending", "applying"], ["failed", "failed"], ["excluded", "excluded"]].forEach(function (entry) {
      if (value[entry[0]]) parts.push(value[entry[0]] + " " + entry[1]);
    });
    return parts.join(" / ") || "No linked subscriptions";
  }
  function stateLabel(value) {
    if (value.state === "excluded") return "Excluded (" + (value.mode === "custom" ? "custom" : "locked") + ")";
    return {in_sync: "Updated", pending: "Waiting for plan update", applying: "Applying services", failed: "Needs attention"}[value.state] || "Unknown";
  }
  function shouldPoll(value) { return value.state === "pending"; }
  if (typeof module !== "undefined" && module.exports) {
    module.exports = {requirements: requirements, wordPressError: wordPressError, summary: summary, stateLabel: stateLabel, shouldPoll: shouldPoll};
  }
  if (typeof document === "undefined") return;

  var mounted = new WeakSet();
  function mount(scope) {
    scope.querySelectorAll("[data-np-hosting-controls]").forEach(function (panel) {
      if (mounted.has(panel)) return;
      mounted.add(panel);
      var label = panel.querySelector("[data-np-plan-search]");
      var input = label.querySelector("input");
      var rows = panel.querySelectorAll("[data-np-plan-name]");
      var empty = panel.querySelector("[data-np-no-plans]");
      function update() {
        var query = input.value.trim().toLowerCase(), matches = 0;
        rows.forEach(function (row) {
          row.hidden = !row.dataset.npPlanName.toLowerCase().includes(query);
          if (!row.hidden) matches++;
        });
        empty.hidden = matches > 0;
      }
      label.hidden = false;
      input.addEventListener("input", update);
      update();
    });
    scope.querySelectorAll('[data-np-plan-editor][action="/plans"]').forEach(function (form) {
      if (mounted.has(form)) return; mounted.add(form);
      var field = form.querySelector('[name="max_wordpress_sites"]');
      var permission = form.querySelector('[name="allow_wordpress_toolkit"][type="checkbox"]');
      var unlimited = form.querySelector('[name="max_wordpress_sites_unlimited"]');
      var lifecycle = form.querySelector('[name="lifecycle_status"]');
      var hint = form.querySelector("[data-np-wordpress-plan-error]");
      if (!field || !permission || !unlimited || !lifecycle) return;
      var guidance = form.querySelector("[data-np-plan-requirements]");
      var previous = "";
      function validate() {
        if (guidance) {
          var messages = readRequirements(form);
          var next = messages.join(" ");
          if (next !== previous) {
            previous = next;
            guidance.hidden = !messages.length;
            guidance.replaceChildren();
            if (messages.length) {
              var title = document.createElement("strong");
              title.textContent = "Review service requirements";
              guidance.appendChild(title);
              var list = document.createElement("ul");
              messages.forEach(function (message) {
                var item = document.createElement("li");
                item.textContent = message;
                list.appendChild(item);
              });
              guidance.appendChild(list);
            }
          }
        }
        var message = wordPressError({enabled: permission.checked, unlimited: unlimited.checked, limit: field.value, lifecycle: lifecycle.value});
        field.setCustomValidity(message);
        field.setAttribute("aria-invalid", message ? "true" : "false");
        if (hint) {
          hint.textContent = message || "Installation allowance applies separately to each subscription.";
          hint.classList.toggle("np-notice-fail", !!message);
          hint.setAttribute("role", message ? "alert" : "note");
        }
      }
      form.addEventListener("input", validate);
      form.addEventListener("change", validate);
      validate();
    });

    scope.querySelectorAll("[data-np-plan-sync]").forEach(function (root) {
      if (mounted.has(root)) return; mounted.add(root);
      var status = root.querySelector("[data-np-sync-summary]");
      var rows = root.querySelector("[data-np-sync-rows]");
      var button = root.querySelector("[data-np-sync-refresh]");
      var id = root.getAttribute("data-plan-id");
      if (!/^[1-9][0-9]*$/.test(id)) return;
      var timer, sequence = 0, controller, attempts = 0, closed = false;
      var signal = window.NakpanelUI && window.NakpanelUI.lifecycle ? window.NakpanelUI.lifecycle.signal(root) : new AbortController().signal;
      function stop() { closed = true; window.clearTimeout(timer); if (controller) controller.abort(); }
      signal.addEventListener('abort', stop, {once:true});
      function render(value) {
        status.textContent = "Revision " + value.revision + ": " + summary(value);
        status.classList.toggle("np-notice-fail", value.state === "failed");
        rows.replaceChildren();
        (value.subscriptions || []).forEach(function (item) {
          var row = document.createElement("div"), link = document.createElement("a"), state = document.createElement("span");
          row.className = "np-plan-sync-row";
          link.textContent = item.name || "Subscription " + item.id;
          if (Number.isSafeInteger(item.id) && item.id > 0) link.href = "/subscriptions/" + item.id;
          state.textContent = stateLabel(item);
          row.append(link, state);
          rows.appendChild(row);
          if (item.error) {
            var error = document.createElement("div"), next = document.createElement("p"), raw = document.createElement("details"), caption = document.createElement("summary"), output = document.createElement("pre");
            error.className = "np-notice np-notice-fail";
            next.textContent = "The new limits were not applied, and the current ones still are. Open the subscription to choose another plan or correct it.";
            caption.textContent = "Technical details";
            output.textContent = item.error;
            raw.className = "np-technical";
            raw.append(caption, output);
            error.append(next, raw);
            rows.appendChild(error);
          }
        });
      }
      function refresh(manual) {
        if (closed) return;
        if (manual) attempts = 0;
        window.clearTimeout(timer);
        if (controller) controller.abort();
        controller = new AbortController();
        var current = ++sequence;
        button.disabled = true;
        fetch("/plans/" + id + "/sync-status", {credentials:"same-origin", signal:controller.signal, headers:{Accept:"application/json"}})
          .then(function (response) {
            if (response.status === 401 || response.status === 403) throw new Error("Sign in again to refresh synchronization.");
            if (!response.ok) throw new Error("Could not refresh synchronization. Your saved plan has not changed.");
            return response.json();
          }).then(function (data) {
            if (closed || current !== sequence) return;
            render(data.synchronization);
            if (shouldPoll(data.synchronization) && ++attempts < 60) timer = window.setTimeout(function () { refresh(false); }, 2000);
          }).catch(function (error) {
            if (error.name !== "AbortError" && !closed && current === sequence) status.textContent = error.message;
          }).finally(function () {
            if (current === sequence && !closed) button.disabled = false;
          });
      }
      button.addEventListener("click", function () { refresh(true); });
      window.addEventListener("pagehide", stop, {once:true,signal:signal});
      refresh(false);
    });
  }
  if (window.NakpanelUI && window.NakpanelUI.lifecycle) window.NakpanelUI.lifecycle.onMount(mount);
  mount(document);
}());
