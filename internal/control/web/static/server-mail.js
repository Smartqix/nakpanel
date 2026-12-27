/* Tools & Settings: mail service, delivery queue and mail logs. Needs server.js. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var claim = kit.claim, each = kit.each, lifetime = kit.lifetime, mountEach = kit.mountEach, replaceTableWithMessage = kit.replaceTableWithMessage;
  var logCount = ui.server.logCount;

  function loadMailStatus() {
    var status = document.querySelector("[data-np-mail-status]");
    if (!status || !window.fetch) return;
    var signal = lifetime(status);
    fetch("/mail/status", { credentials: "same-origin", signal: signal })
      .then(function (response) { return response.json().then(function (data) { if (!response.ok || !data.ok) throw new Error("status unavailable"); return data.status; }); })
      .then(function (data) {
        if (signal.aborted) return;
        var state = document.querySelector("[data-np-mail-state]");
        var version = document.querySelector("[data-np-mail-version]");
        var listeners = document.querySelector("[data-np-mail-listeners]");
        var queue = document.querySelector("[data-np-mail-queue]");
        var healthCopy = document.querySelector("[data-np-mail-health-copy]");
		var error = document.querySelector("[data-np-mail-status-error]");
        if (state) { state.textContent = ui.format.state(data.state); state.className = "np-pill " + (data.state === "active" ? "np-pill-ok" : data.state && data.state !== "unknown" ? "np-pill-fail" : "np-pill-susp"); }
        if (version) version.textContent = data.version || data.state || "Unknown";
        if (listeners) listeners.textContent = (data.listeners || []).join(", ") || "None detected";
        if (queue) queue.textContent = String(data.total_queued || 0);
        if (healthCopy) healthCopy.textContent = data.state === "active" ? ((data.version || "Stalwart") + " responding") : (data.last_error || "Agent reported " + (data.state || "unknown"));
		if (error) { error.textContent = data.last_error || ""; error.hidden = !data.last_error; }
      })
      .catch(function () {
        if (signal.aborted) return;
        var state = document.querySelector("[data-np-mail-state]");
        var version = document.querySelector("[data-np-mail-version]");
        var healthCopy = document.querySelector("[data-np-mail-health-copy]");
        if (state) { state.textContent = "Unavailable"; state.className = "np-pill np-pill-fail"; }
        if (version) version.textContent = "Status unavailable";
        if (healthCopy) healthCopy.textContent = "Agent status unavailable";
		var error = document.querySelector("[data-np-mail-status-error]");
		if (error) { error.textContent = "Could not read Stalwart status from the agent."; error.hidden = false; }
      });
  }

  function loadMailQueue(form) {
    var target = document.querySelector("[data-np-mail-queue-rows]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    form = form || document.querySelector("[data-np-mail-queue-filter]");
    var status = document.querySelector("[data-np-mail-queue-state]");
    var params = form ? new URLSearchParams(new FormData(form)) : new URLSearchParams("limit=50");
    if (pageSignal.aborted) return;
    if (target.npQueueRead) target.npQueueRead.abort();
    var read = target.npQueueRead = new AbortController();
    function cancel() { read.abort(); }
    pageSignal.addEventListener("abort", cancel, {once: true});
    if (status) status.textContent = "";
    replaceTableWithMessage(target, 6, "Loading queue metadata…");
    fetch("/tools-settings/mail/queue?" + params.toString(), {
      credentials: "same-origin", signal: read.signal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (read.signal.aborted) return;
      if (!response.ok || response.redirected) throw {status: response.redirected ? 401 : response.status};
      return response.json();
    }).then(function (payload) {
      if (read.signal.aborted) return;
      if (!payload || !payload.ok || !payload.queue || !Array.isArray(payload.queue.messages)) throw new Error("Missing queue metadata");
      var queue = payload.queue;
      target.replaceChildren();
      queue.messages.forEach(function (message) {
        var recipients = 0;
        (message.domains || []).forEach(function (domain) { recipients += (domain.recipients || []).length; });
        var row = document.createElement("tr");
        [
          message.id || "Unknown",
          message.return_path || "Envelope sender unavailable",
          message.state || "unknown",
          String(recipients),
          ui.format.time(message.created_at),
          String(message.size_bytes || 0) + " B"
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["ID", "Sender", "State", "Recipients", "Created", "Size"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        target.appendChild(row);
      });
      if (!target.children.length) {
        var filtered = params.get("state") || params.get("older_than_minutes");
        var empty = filtered ? "No queued messages match these filters." : "The mail queue is empty.";
        replaceTableWithMessage(target, 6, queue.truncated ? "No matches in the first results. Narrow the filters." : empty);
      } else if (status) {
        status.textContent = queueSummary(queue);
      }
    }).catch(function (error) {
      if (read.signal.aborted) return;
      var failure = "Queue unavailable. Refresh the queue or check Mail server settings.";
      if (error.status === 400) failure = "Check the filters and refresh the queue.";
      if (error.status === 401) failure = "Sign in again to view the queue.";
      if (error.status === 403) failure = "Only administrators can view the queue.";
      if (error.status === 503 || error.status === 504) failure = "Queue temporarily unavailable. Wait a moment and refresh the queue.";
      if (status) status.textContent = failure;
      replaceTableWithMessage(target, 6, status ? "Queue metadata not loaded." : failure);
    }).finally(function () {
      pageSignal.removeEventListener("abort", cancel);
      if (!pageSignal.aborted && target.npQueueRead === read) delete target.npQueueRead;
    });
  }

  function queueSummary(queue) {
    var deferred = 0, oldest = Infinity;
    queue.messages.forEach(function (message) {
      if (message.state === "deferred") deferred++;
      var time = Date.parse(message.created_at);
      if (time > 0) oldest = Math.min(oldest, time);
    });
    var count = queue.messages.length;
    var summary = count + (count === 1 ? " message shown" : " messages shown") + " · " + deferred + " deferred";
    if (Number.isFinite(oldest)) {
      var age = Math.max(0, Math.floor((Date.now() - oldest) / 60000));
      summary += " · Oldest " + (age >= 60 ? Math.floor(age / 60) + " h" : age + " min");
    }
    return summary + (queue.truncated ? " · Results truncated" : "");
  }

  function loadMailLogs(form) {
    var target = document.querySelector("[data-np-mail-log-rows]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    form = form || document.querySelector("[data-np-mail-log-filter]");
    var params = form ? new URLSearchParams(new FormData(form)) : new URLSearchParams("since_minutes=60&limit=100");
    var request = target.dataset.request = String(Number(target.dataset.request || 0) + 1);
    var status = document.querySelector("[data-np-mail-log-state]");
    if (status) status.textContent = "";
    replaceTableWithMessage(target, 3, "Loading delivery logs…");
    fetch("/tools-settings/mail/logs?" + params.toString(), {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted || target.dataset.request !== request) return;
        if (!response.ok || !payload.ok || !payload.logs) throw new Error(payload.error || "Mail logs are unavailable");
        return payload.logs;
      });
    }).then(function (logs) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      target.replaceChildren();
      (logs.entries || []).forEach(function (entry) {
        var row = document.createElement("tr");
        [
          ui.format.time(entry.timestamp),
          String(entry.priority),
          entry.message || ""
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["Time", "Priority", "Message"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        target.appendChild(row);
      });
      if (!target.children.length) replaceTableWithMessage(target, 3, "No delivery events in this time window.");
      if (status) status.textContent = logCount(logs);
    }).catch(function () {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      replaceTableWithMessage(target, 3, "Mail logs could not be loaded.");
    });
  }

  document.addEventListener("submit", function (event) {
    var queue = event.target.closest("[data-np-mail-queue-filter]");
    var logs = !queue && event.target.closest("[data-np-mail-log-filter]");
    if (!queue && !logs) return;
    event.preventDefault();
    if (queue) loadMailQueue(queue);
    else loadMailLogs(logs);
  });

  kit.start(function (root) {
    mountEach("[data-np-mail-status]", root, function () { loadMailStatus(); });
    mountEach("[data-np-delivery-nav]", root, function (nav) {
      var signal = lifetime(nav);
      function select() {
        var active = window.location.hash === "#delivery-logs" ? "#delivery-logs" : "#queue";
        each("a", nav, function (link) {
          var panel = document.getElementById(link.hash.slice(1));
          panel.hidden = link.hash !== active;
          if (panel.hidden) {
            link.removeAttribute("aria-current");
            var rows = panel.querySelector("[data-np-mail-queue-rows]");
            if (rows && rows.npQueueRead) {
              rows.npQueueRead.abort();
              panel.dataset.refreshQueue = "true";
            }
          } else {
            link.setAttribute("aria-current", "page");
            if (claim(panel, "load") || panel.dataset.refreshQueue) {
              delete panel.dataset.refreshQueue;
              if (active === "#queue") loadMailQueue();
              else loadMailLogs();
            }
          }
        });
      }
      each("a", nav, function (link) {
        link.addEventListener("click", function (event) {
          if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
          event.preventDefault();
          window.history.replaceState(window.history.state, "", link.hash);
          select();
        });
      });
      window.addEventListener("hashchange", select, {signal: signal});
      select();
    });
  });
})();
