/* Tools & Settings: panel backups and their schedules. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var askConfirmation = kit.askConfirmation, claim = kit.claim, csrfToken = kit.csrfToken, lifetime = kit.lifetime,
    mountEach = kit.mountEach, replaceTableWithMessage = kit.replaceTableWithMessage;

  function remoteBackupPayload(f) {
    var s3 = f.kind === 's3';
    return {create_only:true, name:f.name, kind:f.kind, schedule_cron:f.frequency && f.frequency !== "custom" ? f.frequency : f.schedule_cron, retention_count:Number(f.retention_count),
      retention_days:Number(f.retention_days), include_mail_data:!!f.include_mail_data,
      settings:s3 ? {endpoint:f.endpoint, bucket:f.bucket, region:f.region, prefix:f.prefix} :
        {host:f.host, port:Number(f.port), path:f.path, username:f.username, host_key:f.host_key},
      credential:s3 ? {access_key:f.access_key, secret_key:f.secret_key} : {password:f.password}};
  }

  function loadServerBackups() {
    var state = document.querySelector("[data-np-backup-state]");
    if (!state || !window.fetch) return;
    var pageSignal = lifetime(state);
    var request = String(Number(state.dataset.request || 0) + 1);
    state.dataset.request = request;
    function current() { return !pageSignal.aborted && state.dataset.request === request; }
    var refresh = document.querySelector("[data-np-backup-refresh]");
    var init = document.querySelector("[data-np-backup-key-init]");
    var guidance = document.querySelector("[data-np-recovery-guidance]");
    if (refresh) refresh.disabled = true;
    if (init) init.disabled = true;
    return fetch("/tools-settings/backups/status", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok) throw new Error(payload.error || "Server backups are unavailable");
        return payload;
      });
    }).then(function (payload) {
      if (!current()) return;
      state.textContent = payload.recovery_status || "Verification needed";
      state.className = "np-pill " + (payload.recovery_status === "Remote copy verified" ? "np-pill-ok" : "np-pill-pend");
      if (guidance) guidance.textContent = payload.recovery_guidance || "";
      if (init) init.disabled = init.hidden = payload.key_present !== false;
      var keyCopy = document.querySelector("[data-np-backup-key]");
      if (keyCopy) keyCopy.textContent = payload.key_present ? ("Present (fingerprint " + payload.key_fingerprint + ")") : "Not generated yet";
      var smtpWarning = document.querySelector("[data-np-backup-smtp-warning]");
      if (smtpWarning) smtpWarning.hidden = !!payload.smtp_configured;
      var destinations = payload.destinations || [];
      var backups = payload.backups || [];
      renderIncrementalSchedules(payload.incremental);
      var schedules = {"0 2 * * *":"Daily at 02:00", "0 */6 * * *":"Every 6 hours", "0 2 * * 0":"Sunday at 02:00"};
      var labels = {active:"Verified", pending:"Queued", running:"Creating archive", uploading:"Uploading", verifying:"Verifying", failed:"Failed", deleting:"Deleting", delete_failed:"Removal failed"};
      function backupLabel(item) {
        if (item.status === "active" && !item.verified_at) return "Unverified";
        return labels[item.status] || item.status;
      }
      var feedback = document.querySelector("[data-np-backup-error]");
      if (feedback && feedback.dataset.job) {
        var job = backups.find(function (item) { return String(item.id) === feedback.dataset.job; });
        if (!job || !["pending","running","uploading","verifying"].includes(job.status)) {
          delete feedback.dataset.job;
          feedback.hidden = !job;
          feedback.textContent = job ? job.destination_name + " · " + backupLabel(job) : "";
          feedback.setAttribute("role",job && job.status === "failed" ? "alert" : "status");
        }
      }
      var countCopy = document.querySelector("[data-np-backup-destination-count]");
      if (countCopy) countCopy.textContent = String(destinations.length);
      var destRows = document.querySelector("[data-np-backup-destinations]");
      if (destRows) {
        destRows.replaceChildren();
        if (!destinations.length) {
          replaceTableWithMessage(destRows, 6, "No destinations configured yet.");
        }
        destinations.forEach(function (dest) {
          var row = document.createElement("tr");
          var schedule = schedules[dest.schedule_cron] || dest.schedule_cron || "";
          if (schedule && !/^(CRON_)?TZ=/.test(schedule)) schedule += " (server time)";
          if (dest.next_scheduled_at) schedule += " · " + (Date.parse(dest.next_scheduled_at) <= Date.now() ? "Due " : "Next ") + ui.format.time(dest.next_scheduled_at);
          [dest.name, dest.kind.toUpperCase() + (dest.include_mail_data ? " · Mail included" : " · Mail excluded"), dest.enabled ? schedule : "Paused",
            dest.retention_count + (dest.retention_count === 1 ? " copy" : " copies") + (dest.retention_days ? " · " + dest.retention_days + " days" : " · No age limit"),
            (dest.last_succeeded_at ? ui.format.time(dest.last_succeeded_at) : "Awaiting first backup") +
              (dest.last_error ? " · " + dest.last_error : "")
          ].forEach(function (value, i) {
            var cell = document.createElement("td");
            cell.dataset.label = ["Name","Storage","Schedule","Retention","Last verification"][i];
            cell.textContent = value;
            row.appendChild(cell);
          });
          var actions = document.createElement("td");
          actions.dataset.label = "Actions";
          var runButton = document.createElement("button");
          runButton.type = "button";
          runButton.className = "np-btn np-btn-secondary np-backup-run";
          var busy = backups.some(function (item) {
            return item.destination_name === dest.name && ["pending","running","uploading","verifying"].includes(item.status);
          });
          runButton.textContent = busy ? "In progress" : "Run now";
          runButton.setAttribute("aria-label", runButton.textContent + " · " + dest.name);
          runButton.disabled = !payload.key_present || busy;
          runButton.addEventListener("click", function () { backupAction("/tools-settings/backups/run", {destination: dest.name}, "Backup queued for " + dest.name + ". Refresh status to follow progress.",runButton); });
          var testButton = document.createElement("button");
          testButton.type = "button";
          testButton.className = "np-btn np-btn-secondary";
          testButton.textContent = "Test";
          testButton.setAttribute("aria-label","Test connection · " + dest.name);
          testButton.addEventListener("click", function () { backupAction("/tools-settings/backups/destinations/test", {name: dest.name}, "Connection verified for " + dest.name + ". Run a backup to verify the archive.",testButton); });
          var group = document.createElement("div");
          group.className = "np-destination-actions";
          group.append(testButton, runButton);
          actions.appendChild(group);
          row.appendChild(actions);
          destRows.appendChild(row);
        });
      }
      var latestCopy = document.querySelector("[data-np-backup-latest]");
      if (latestCopy) latestCopy.textContent = backups.length ? (backupLabel(backups[0]) + " · " + (backups[0].destination_name || "Server") + " · " + ui.format.time(backups[0].created_at)) : "No archives yet";
      var rows = document.querySelector("[data-np-backup-rows]");
      if (rows) {
        rows.replaceChildren();
        if (!backups.length) {
          replaceTableWithMessage(rows, 6, "No server backups recorded yet.");
        }
        backups.forEach(function (item) {
          var row = document.createElement("tr");
          [String(item.id), item.destination_name || "—", backupLabel(item), item.archive_name || "—",
            item.size_bytes ? ui.format.size(item.size_bytes) : "-",
            item.verified_at ? ui.format.time(item.verified_at) + (item.manifest && item.manifest.mail_included ? " · Mail pause " + item.manifest.stalwart_paused_ms + " ms" : "") : (item.status === "failed" ? (item.last_error || "Verification failed") : "Pending")
          ].forEach(function (value, i) {
            var cell = document.createElement("td");
            cell.dataset.label = ["ID","Destination","Status","Archive","Size","Verification"][i];
            cell.textContent = value;
            row.appendChild(cell);
          });
          rows.appendChild(row);
        });
      }
    }).catch(function (err) {
      if (!current()) return;
      state.textContent = "Status unavailable";
      state.className = "np-pill np-pill-fail";
      if (init) init.hidden = init.disabled = true;
      if (guidance) guidance.textContent = (err.message || "Could not load backups.") + " Refresh status to retry.";
      var smtp = document.querySelector("[data-np-backup-smtp-warning]");
      if (smtp) smtp.hidden = true;
      ["key", "destination-count", "latest"].forEach(function (name) {
        var field = document.querySelector("[data-np-backup-" + name + "]");
        if (field) field.textContent = "Unavailable";
      });
      replaceTableWithMessage(document.querySelector("[data-np-backup-destinations]"),6,"Destinations unavailable.");
      replaceTableWithMessage(document.querySelector("[data-np-backup-rows]"),6,"Archive history unavailable.");
      renderIncrementalSchedules(null);
    }).finally(function () {
      if (current() && refresh) refresh.disabled = false;
    });
  }

  function renderIncrementalSchedules(schedules) {
    var rows = document.querySelector("[data-np-incremental-rows]");
    if (!rows) return;
    if (!Array.isArray(schedules) || !schedules.length) {
      replaceTableWithMessage(rows, 5, Array.isArray(schedules) ? "No repositories registered yet." : "Could not read incremental schedules.");
      return;
    }
    rows.replaceChildren();
    schedules.forEach(function (item) {
      var row = document.createElement("tr");
      var labels = {waiting:"Waiting", running:"Verifying", verified:"Verified", failed:"Check operator log", blocked:"Plan or site blocked", capacity:"Limit reached"};
      var active = item.status === "running" && Date.parse(item.started_at) > Date.now()-7200000;
      var due = item.enabled && Date.parse(item.next_at) <= Date.now();
      var full = item.used_snapshots >= item.max_snapshots;
      var state = item.status === "running" && !active ? "Check stalled run" : labels[item.status];
      var timing = item.enabled ? (due ? "Due since " : "") + ui.format.time(item.next_at) : "Paused";
      var periods = {6:"Every 6 hours",24:"Daily",168:"Weekly"};
      var cells = [item.domain, item.storage.toUpperCase()+" · "+item.used_snapshots+" of "+item.max_snapshots+" snapshots · "+ui.format.megabytes(item.max_source_mb)+" per run",
        timing + (item.enabled ? " · "+periods[item.frequency_hours] : ""),
        (state || "Unknown") + (item.verified_at ? " · Last verified "+ui.format.time(item.verified_at) : ""), ""];
      cells.forEach(function(value, index) {
        var cell = document.createElement("td");
        cell.dataset.label = ["Website","Storage limits","Next run","Restore verification","Actions"][index];
        cell.textContent = value;
        row.appendChild(cell);
      });
      var controls = document.createElement("div");
      controls.className = "np-row-actions";
      row.lastElementChild.appendChild(controls);
      var select = document.createElement("select");
      select.setAttribute("aria-label","Frequency for "+item.domain);
      Object.keys(periods).forEach(function (v) {
        var option = document.createElement("option");
        option.value = v;
        option.textContent = periods[v];
        select.appendChild(option);
      });
      select.value = String(item.frequency_hours);
      function action(verb, label, message) {
        var button = document.createElement("button");
        button.type = "button";
        button.className = "np-btn np-btn-secondary";
        button.textContent = label;
        button.setAttribute("aria-label",label+" for "+item.domain);
        button.addEventListener("click",function () {
          backupAction("/tools-settings/backups/incremental",{action:verb,site_id:item.site_id,revision:item.revision,frequency_hours:Number(select.value)},message+" "+item.domain+".",button);
        });
        controls.appendChild(button);
      }
      if (item.enabled) {
        if (!active && !due && !full) action("run","Run now","Backup requested for");
        action("pause","Pause","Schedule paused for");
      } else if (active || full) {
        controls.textContent = full ? "Review storage" : "Finishing current run";
      } else {
        controls.appendChild(select);
        action("enable","Enable","Schedule enabled for");
      }
      rows.appendChild(row);
    });
  }

  function requestBackupAuthorization() {
    var details = document.querySelector("[data-np-backup-auth]");
    if (!details) return;
    details.open = true;
    var notice = details.querySelector("[data-np-reauth-status]");
    if (notice) {
      notice.hidden = false;
      notice.setAttribute("role","status");
      notice.textContent = "Your authorization expired. Confirm your password, then retry the action.";
    }
    details.querySelector("input[type=password]").focus();
  }

  function backupAction(url, body, successMessage, trigger) {
    if (trigger && trigger.disabled) return;
    if (trigger) trigger.disabled = true;
    var error = document.querySelector(body.site_id ? "[data-np-incremental-status]" : "[data-np-backup-error]");
    var signal = lifetime(error || document.querySelector('#main-content'));
    if (error) {
      if (error.dataset) delete error.dataset.job;
      if (error.setAttribute) error.setAttribute("role","status");
      error.hidden = false;
      error.textContent = body.site_id ? "Updating schedule…" : body.name ? "Testing " + body.name + "…" : body.destination ? "Queuing backup…" : "Generating key…";
    }
    return fetch(url, {
      method: "POST",
      signal: signal,
      credentials: "same-origin",
      headers: {
        "Accept": "application/json",
        "Content-Type": "application/json",
        "X-Nakpanel-CSRF": csrfToken()
      },
      body: JSON.stringify(body || {})
    }).then(function (response) {
      return response.json().then(function (payload) {
        if (signal.aborted) return;
        if (!response.ok || !payload.ok) throw Object.assign(new Error(payload.error || "The backup action failed."), {status:response.status});
        return payload;
      });
    }).then(function (payload) {
      if (signal.aborted) return;
      if (payload.key) {
        var output = document.querySelector("[data-np-backup-key-output]");
        if (output) {
          var reveal = document.querySelector("[data-np-key-reveal]");
          output.textContent = payload.key;
          output.hidden = false;
          if (reveal) { reveal.hidden = false; output.focus(); }
          if (trigger) trigger.hidden = true;
        }
      }
      if (error) {
        if (payload.backup_id) error.dataset.job = String(payload.backup_id);
        error.textContent = successMessage || "Done.";
        error.hidden = !!payload.key;
      }
      if (!body.name) return loadServerBackups();
    }).catch(function (err) {
      if (signal.aborted) return;
      if (err.status === 428) requestBackupAuthorization();
      if (error) {
        error.setAttribute("role","alert");
        error.textContent = err.status === 428 ? "Confirm your administrator password here, then retry." : err.message || "The backup action failed.";
        error.hidden = false;
      }
    }).finally(function () {
      if (!signal.aborted && trigger && !trigger.hidden) trigger.disabled = false;
    });
  }

  function bindBackupControls(root) {
    var refresh = root.querySelector('[data-np-backup-refresh]');
    if (refresh && claim(refresh, "refreshBackups")) refresh.addEventListener("click", loadServerBackups);
    var form = root.querySelector('[data-np-remote-storage]');
    if (form && claim(form, "remoteStorage")) {
      var kind = form.elements.kind;
      var frequency = form.elements.frequency;
      var cron = form.elements.schedule_cron;
      var message = form.querySelector('[data-storage-status]');
      var signal = lifetime(form);
      function update() {
        form.querySelector('[data-custom-cron]').hidden = cron.disabled = frequency.value !== "custom";
        form.querySelectorAll('[data-storage]').forEach(function (group) {
          group.hidden = group.disabled = group.dataset.storage !== kind.value;
        });
      }
      update();
      kind.addEventListener('change', update);
      frequency.addEventListener('change', update);
      form.addEventListener('submit', async function (event) {
        event.preventDefault();
        event.stopPropagation();
        var submit = form.querySelector('button[type=submit]');
        if (submit.disabled) return;
        var fields = Object.fromEntries(new FormData(form));
        var data = remoteBackupPayload(fields);
        submit.disabled = true;
        message.setAttribute("role","status");
        message.textContent = 'Saving schedule…';
        try {
          var response = await fetch(form.action, {method:'POST', credentials:'same-origin', signal:signal,
            headers:{Accept:'application/json','Content-Type':'application/json','X-Nakpanel-CSRF':csrfToken()},
            body:JSON.stringify(data)});
          var result = await response.json();
          if (signal.aborted) return;
          if (!response.ok || !result.ok) throw Object.assign(new Error(result.error || 'Could not save the schedule.'), {status:response.status});
          form.reset();
          update();
          message.textContent = 'Schedule saved for ' + data.name + '. Test the connection, then run a backup.';
          loadServerBackups();
        } catch (err) {
          if (!signal.aborted) {
            if (err.status === 428) requestBackupAuthorization();
            message.setAttribute("role","alert");
            message.textContent = err.status === 428 ? "Confirm your administrator password, re-enter your storage credentials and save again." : err.message;
          }
        } finally {
          form.querySelectorAll('input[type=password],[name=access_key]').forEach(function (input) { input.value = ''; });
          submit.disabled = false;
        }
      });
    }
    var keyButton = root.querySelector("[data-np-backup-key-init]");
    if (keyButton && claim(keyButton, "bindBackupControls")) {
      keyButton.addEventListener("click", async function () {
        var signal = lifetime(keyButton);
        if (keyButton.disabled || keyButton.hidden) return;
        var approved = await askConfirmation("You’ll see the key only once. Save it offline. You’ll need it for server recovery.",keyButton);
        if (!approved || signal.aborted || keyButton.hidden || keyButton.disabled) return;
        backupAction("/tools-settings/backups/key/init", {}, "Archive key generated.", keyButton);
      });
    }
    var hide = root.querySelector("[data-np-key-hide]");
    if (hide && claim(hide,"hideBackupKey")) {
      hide.addEventListener("click",function () {
        var output = root.querySelector("[data-np-backup-key-output]");
        output.textContent = "";
        output.hidden = true;
        root.querySelector("[data-np-key-reveal]").hidden = true;
        refresh.focus();
      });
    }
  }

  kit.start(function (root) {
    mountEach("[data-np-backup-state]", root, function () { loadServerBackups(); });
    bindBackupControls(root);
  });
})();
