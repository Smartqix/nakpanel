/* Tools & Settings: services, logs, updates, power and server databases. Needs service-controls.js. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var clearSensitiveInputs = kit.clearSensitiveInputs, closeDialog = kit.closeDialog, csrfToken = kit.csrfToken,
    each = kit.each, later = kit.later, lifetime = kit.lifetime, mountEach = kit.mountEach, openDialog = kit.openDialog,
    prepareForms = kit.prepareForms, refreshPage = kit.refreshPage, replaceTableWithMessage = kit.replaceTableWithMessage,
    setFormBusy = kit.setFormBusy;

  var serviceTracker = null, serviceTrackerRoot = null, serviceInventoryResult = "";

  function filterSettings(value) {
    var page = document.querySelector(".np-settings-page");
    if (!page) return;
    var query = (value || "").trim().toLowerCase();
    var visible = 0;
    each("[data-np-settings-category]", page, function (category) {
      var categoryVisible = 0;
      each("[data-np-settings-tool]", category, function (tool) {
        var content = (tool.textContent + " " + (tool.getAttribute("data-np-settings-keywords") || "")).toLowerCase();
        var matches = query.split(/\s+/).every(function (term) { return content.indexOf(term) !== -1; });
        tool.hidden = !matches;
        if (matches) {
          visible += 1;
          categoryVisible += 1;
        }
      });
      category.hidden = categoryVisible === 0;
    });
    var count = page.querySelector("[data-np-settings-result-count]");
    var empty = page.querySelector("[data-np-settings-empty]");
    if (count) count.textContent = visible + (query ? (visible === 1 ? " match" : " matches") : (visible === 1 ? " tool" : " tools"));
    if (empty) empty.hidden = visible !== 0;
  }

  function loadServerInventory(refresh) {
    var target = document.querySelector("[data-np-settings-inventory]");
    if (!target || !window.fetch || document.querySelector('#np-confirmation-dialog[open]')) return Promise.resolve(false);
    var pageSignal = lifetime(target);
    var request = target.npInventoryRequest = {
      method: refresh ? "POST" : "GET", credentials: "same-origin", signal: pageSignal,
      headers: { "Accept": "application/json" }
    };
    // The read endpoint may reuse a snapshot. Only the explicit refresh is
    // audited and asks the agent for live service and host information.
    if (refresh) request.headers["X-Nakpanel-CSRF"] = csrfToken();
    function current() { return !pageSignal.aborted && target.npInventoryRequest === request; }
    var shutdown = document.querySelector('[data-np-power-action="shutdown"]');
    var guidance = document.querySelector("[data-np-power-guidance]");
    var setText = function (selector, value) {
      each(selector, document, function (element) { element.textContent = value; });
    };
    return fetch(refresh ? "/tools-settings/inventory/refresh" : "/tools-settings/inventory", request)
      .then(function (response) {
        if (!current()) return;
        return response.json().then(function (data) {
          if (!current()) return;
          if (!response.ok || !data.ok || !data.inventory) throw new Error("inventory unavailable");
          return data;
        });
      })
      .then(function (payload) {
        if (!current()) return false;
        // Keep the selected form and its focus target mounted until confirmation closes.
        if (document.querySelector('#np-confirmation-dialog[open]')) return false;
        var inventory = payload.inventory;
        var cached = payload.cached === true;
        target.dataset.host = cached ? "" : (inventory.hostname || "");
        if (shutdown) shutdown.disabled = !target.dataset.host;
        if (guidance) guidance.hidden = !!target.dataset.host;
        function formatBytes(value) { return Number(value) || value === 0 ? ui.format.size(value) : "Unknown"; }
        var status = cached ? "cached" : (inventory.status || "unknown").toLowerCase();
        var statusClass = status === "healthy" ? "np-pill-ok" : (status === "warning" || status === "pending" ? "np-pill-pend" : (status === "critical" ? "np-pill-fail" : "np-pill-susp"));
        var state = document.querySelector("[data-np-server-inventory-state]");
        var checked = inventory.checked_at ? ui.format.time(inventory.checked_at) : "time unknown";
        if (state) { state.textContent = ui.format.state(status); state.className = "np-pill " + statusClass; }
        setText("[data-np-server-inventory-copy]", (inventory.hostname || "Host") + " · checked " + checked + (inventory.last_error ? " · " + inventory.last_error : ""));
        var time = inventory.time || {};
        var services = inventory.services || [];
        var serviceCount = services.length;
        var serviceFailed = services.filter(function (service) { return service.available && (service.active_state === "failed" || (service.result && service.result !== "success")); }).length;
        var serviceRunning = services.filter(function (service) { return service.available && service.active_state === "active" && (!service.result || service.result === "success"); }).length;
        var serviceUnavailable = services.filter(function (service) { return !service.available; }).length;
        setText("[data-np-service-running]", String(serviceRunning));
        setText("[data-np-service-stopped]", String(serviceCount - serviceFailed - serviceRunning - serviceUnavailable));
        var failures = document.querySelector("[data-np-service-failed]");
        if (failures) {
          failures.textContent = String(serviceFailed);
          failures.classList.toggle("has-failures", serviceFailed > 0);
        }
        setText("[data-np-service-unavailable]", String(serviceUnavailable));
        setText("[data-np-service-checked]", ui.format.time(inventory.checked_at));
        setText("[data-np-service-host]", inventory.hostname || "Host");
        setText("[data-np-focus-hostname]", inventory.hostname || "Unknown");
        setText("[data-np-focus-os]", inventory.operating_system || "Unknown");
        setText("[data-np-focus-kernel]", inventory.kernel || "Unknown");
        setText("[data-np-focus-architecture]", inventory.architecture || "Unknown");
        setText("[data-np-focus-time]", time.available ? (time.synchronized ? "Synchronized" : (time.sync_enabled ? "Not synchronized" : "Disabled")) : "Unknown");
        setText("[data-np-focus-zone]", time.available && time.timezone || "Unknown");
        var local = time.available && time.local_time;
        setText("[data-np-focus-local-time]", local && !local.startsWith("0001-") ? local.slice(0, 19).replace("T", " ") : "Unknown");
        var minutes = Math.floor(inventory.uptime_seconds / 60);
        setText("[data-np-focus-uptime]", inventory.uptime_seconds > 0 ? Math.floor(minutes / 1440) + "d " + Math.floor(minutes / 60) % 24 + "h " + (minutes % 60) + "m" : "Unknown");
        var load = inventory.load_average;
        setText("[data-np-focus-load]", load && load.length === 3 ? load.join(" · ") : "Unknown");
        var disk = (inventory.filesystems || []).find(function (fs) { return fs.mountpoint === "/"; });
        setText("[data-np-focus-disk]", disk && disk.total_bytes ? formatBytes(disk.available_bytes) + " available / " + formatBytes(disk.total_bytes) : "Unknown");
        setText("[data-np-focus-cpu]", inventory.cpu_count ? (inventory.cpu_count + " logical CPUs") : "Unknown");
        setText("[data-np-focus-memory]", inventory.memory && inventory.memory.total_bytes ? (formatBytes(inventory.memory.available_bytes) + " available / " + formatBytes(inventory.memory.total_bytes)) : "Unknown");

        var serviceList = document.querySelector("[data-np-focus-services]");
        if (serviceList) {
          var controllable = {
            "web": true, "dns": true, "mail": true,
            "php-8.3": true,
            "php-8.4": true, "php-8.5": true, "php-8.6": true
          };
          var groupDefinitions = [
            {id: "control", name: "Control plane", description: "Nakpanel application and privileged host agent.", icon: "settings"},
            {id: "hosting", name: "Hosting services", description: "Tenant-facing web, DNS, and mail services.", icon: "globe"},
            {id: "data", name: "Data & platform", description: "Database and host support services.", icon: "database"},
            {id: "php", name: "PHP runtimes", description: "Installed and discoverable PHP-FPM handlers.", icon: "file-code"},
            {id: "other", name: "Other services", description: "Additional allowlisted system services.", icon: "activity"}
          ];
          var grouped = {};
          groupDefinitions.forEach(function (group) { grouped[group.id] = []; });
          services.forEach(function (service) {
            var group = "other";
            if (service.id === "panel" || service.id === "agent") group = "control";
            else if (service.id === "web" || service.id === "dns" || service.id === "mail") group = "hosting";
            else if (service.id.indexOf("php-") === 0) group = "php";
            else if (["mariadb", "postgresql", "time_sync"].indexOf(service.id) !== -1) group = "data";
            grouped[group].push(service);
          });
          function serviceIcon(name) {
            var svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
            var use = document.createElementNS("http://www.w3.org/2000/svg", "use");
            svg.setAttribute("class", "np-icon");
            svg.setAttribute("viewBox", "0 0 24 24");
            svg.setAttribute("fill", "none");
            svg.setAttribute("stroke", "currentColor");
            svg.setAttribute("stroke-width", "2");
            svg.setAttribute("stroke-linecap", "round");
            svg.setAttribute("stroke-linejoin", "round");
            svg.setAttribute("aria-hidden", "true");
            use.setAttribute("href", "/assets/icons.svg#" + name);
            svg.appendChild(use);
            return svg;
          }
          function serviceState(service) {
            if (!service.available) return {label: "Unavailable", className: "np-pill-susp", row: "unavailable"};
            if (service.active_state === "failed" || (service.result && service.result !== "success")) return {label: "Failed", className: "np-pill-fail", row: "failed"};
            if (service.active_state === "active") return {label: service.sub_state === "running" ? "Running" : "Active", className: "np-pill-ok", row: "running"};
            return {label: "Stopped", className: "np-pill-pend", row: "stopped"};
          }
          function serviceIconName(service) {
            if (service.id === "web") return "globe";
            if (service.id === "dns") return "network";
            if (service.id === "mail") return "mail";
            if (service.id === "mariadb" || service.id === "postgresql") return "database";
            if (service.id.indexOf("php-") === 0) return "file-code";
            if (service.id === "panel" || service.id === "agent") return "settings";
            return "activity";
          }
          var firstLoad = !serviceList.querySelector("[data-np-service-id]");
          function hasFailure(group) {
            return grouped[group.id].some(function (service) { return serviceState(service).row === "failed"; });
          }
          groupDefinitions.sort(function (a, b) { return Number(hasFailure(b)) - Number(hasFailure(a)); });
          serviceList.replaceChildren();
          groupDefinitions.forEach(function (definition) {
            if (!grouped[definition.id].length) return;
            var section = document.createElement("section");
            section.className = "np-settings-service-group";
            section.setAttribute("aria-labelledby", "np-service-group-" + definition.id);
            var header = document.createElement("header");
            var headerIcon = document.createElement("span");
            headerIcon.className = "np-settings-category-icon";
            headerIcon.appendChild(serviceIcon(definition.icon));
            var headerCopy = document.createElement("div");
            var heading = document.createElement("h2");
            heading.id = "np-service-group-" + definition.id;
            heading.textContent = definition.name;
            var description = document.createElement("p");
            description.textContent = definition.description;
            headerCopy.append(heading, description);
            var count = document.createElement("span");
            count.className = "np-service-group-count";
            count.textContent = grouped[definition.id].length + (grouped[definition.id].length === 1 ? " service" : " services");
            header.append(headerIcon, headerCopy, count);
            var rows = document.createElement("div");
            rows.className = "np-settings-service-list";
            grouped[definition.id].forEach(function (service) {
              var state = serviceState(service);
              var row = document.createElement("article");
              row.className = "np-settings-service is-" + state.row;
              var identity = document.createElement("div");
              identity.className = "np-service-identity";
              var identityIcon = document.createElement("span");
              identityIcon.className = "np-service-icon";
              identityIcon.appendChild(serviceIcon(serviceIconName(service)));
              var identityCopy = document.createElement("div");
              var title = document.createElement("strong");
              title.textContent = service.display_name || service.id;
              var detail = document.createElement("small");
              detail.textContent = service.id;
              identityCopy.append(title, detail);
              identity.append(identityIcon, identityCopy);

              var metadata = document.createElement("dl");
              metadata.className = "np-service-metadata";
              [
                ["Startup", service.unit_file_state || "not installed"],
                ["PID", service.main_pid ? String(service.main_pid) : "—"],
                ["Memory", service.memory_bytes ? formatBytes(service.memory_bytes) : "—"]
              ].forEach(function (item) {
                var fact = document.createElement("div");
                var term = document.createElement("dt");
                var value = document.createElement("dd");
                term.textContent = item[0];
                value.textContent = item[1];
                fact.append(term, value);
                metadata.appendChild(fact);
              });

              var stateBlock = document.createElement("div");
              stateBlock.className = "np-service-state";
              var statePill = document.createElement("span");
              statePill.className = "np-pill " + state.className;
              statePill.textContent = state.label;
              stateBlock.appendChild(statePill);
              var detailParts = [];
              var substate = service.sub_state || service.active_state;
              if (service.available && substate && substate.toLowerCase() !== state.label.toLowerCase()) detailParts.push(substate);
              if (service.restart_count) detailParts.push(service.restart_count + (service.restart_count === 1 ? " restart" : " restarts"));
              if (detailParts.length) {
                var stateDetail = document.createElement("small");
                stateDetail.textContent = detailParts.join(" · ");
                stateBlock.appendChild(stateDetail);
              }

              row.dataset.npServiceId = service.id;
              row.id = "service-" + service.id;
              statePill.dataset.npServiceBaseClass = statePill.className;
              statePill.dataset.npServiceBaseText = statePill.textContent;
              statePill.setAttribute("data-np-service-state", "");
              var allowed = cached ? [] : window.NakpanelServices.serviceActions(service);
              var actionControl;
              if (controllable[service.id] && service.available && allowed.length) {
                actionControl = document.createElement("details");
                actionControl.className = "np-settings-service-menu";
                var summary = document.createElement("summary");
                summary.setAttribute("aria-label", "Actions for " + (service.display_name || service.id));
                summary.setAttribute("role", "button");
                summary.setAttribute("aria-expanded", "false");
                actionControl.addEventListener("toggle", function () { summary.setAttribute("aria-expanded", String(actionControl.open)); });
                summary.append(serviceIcon("ellipsis"), document.createTextNode("Actions"));
                var actions = document.createElement("form");
                actions.className = "np-settings-service-actions";
                actions.method = "post";
                actions.action = "/tools-settings/services/action";
                actions.setAttribute("data-np-service-form", "");
                actions.setAttribute("data-np-full-nav", "");
                var idInput = document.createElement("input");
                idInput.type = "hidden";
                idInput.name = "service_id";
                idInput.value = service.id;
                actions.appendChild(idInput);
                allowed.forEach(function (action) {
                  var button = document.createElement("button");
                  button.type = "submit";
                  button.name = "action";
                  button.value = action;
                  button.className = action === "stop" ? "np-service-action-danger" : "";
                  button.textContent = action.charAt(0).toUpperCase() + action.slice(1);
                  if (action === "restart" || action === "stop") {
                    button.setAttribute("data-np-confirm", (action === "restart" ? "Restart " : "Stop ") + (service.display_name || service.id) + "? Hosted workloads may be interrupted.");
                  }
                  actions.appendChild(button);
                });
                actionControl.append(summary, actions);
              } else {
                actionControl = document.createElement("span");
                actionControl.className = "np-service-readonly";
                actionControl.textContent = cached ? "Refresh to verify" : service.available ? "Status only" : "Not installed";
                actionControl.title = service.available ? "Service controls are limited to the supported hosting services. Other maintenance uses its dedicated workflow." : "This service is not installed on this host.";
              }
              row.append(identity, metadata, stateBlock, actionControl);
              rows.appendChild(row);
            });
            section.append(header, rows);
            serviceList.appendChild(section);
          });
          if (!serviceList.children.length) {
            var serviceEmpty = document.createElement("p");
            serviceEmpty.className = "np-empty";
            serviceEmpty.textContent = "No managed services were discovered.";
            serviceList.appendChild(serviceEmpty);
          }
          if (firstLoad && window.location.hash.startsWith("#service-")) {
            var destination = document.getElementById(window.location.hash.slice(1));
            if (destination && serviceList.contains(destination)) {
              destination.tabIndex = -1;
              destination.focus({preventScroll:true});
              destination.scrollIntoView({block:"center"});
            }
          }
          loadServiceOperations();
        }
        return !cached;
      })
      .catch(function () {
        if (!current()) return false;
        var state = document.querySelector("[data-np-server-inventory-state]");
        if (state) { state.textContent = "unavailable"; state.className = "np-pill np-pill-fail"; }
        delete target.dataset.host;
        if (shutdown) shutdown.disabled = true;
        if (guidance) guidance.hidden = false;
        setText("[data-np-server-inventory-copy]", "Inventory unavailable. Check the server connection and try again.");
        var serviceList = document.querySelector("[data-np-focus-services]");
        if (serviceList) {
          serviceList.textContent = "Service inventory is unavailable. Refresh to try again.";
          setText("[data-np-service-host]", "Host unavailable");
          setText("[data-np-service-checked]", "Unknown");
          ["running", "stopped", "failed", "unavailable"].forEach(function (key) { setText("[data-np-service-" + key + "]", "—"); });
        }
        return false;
      });
  }

  function formStatus(form) {
    return form.querySelector("[data-np-extension-status]") || document.querySelector("[data-np-service-operation]");
  }

  function getServiceTracker() {
    var root = document.querySelector("[data-np-focus-services]");
    if (!root || !window.NakpanelServices) return null;
    if (serviceTrackerRoot === root) return serviceTracker;
    if (serviceTracker) serviceTracker.destroy();
    serviceTrackerRoot = root;
    serviceInventoryResult = "";
    serviceTracker = window.NakpanelServices.createServiceTracker({
      isCurrent: function () { return root.isConnected && document.querySelector("[data-np-focus-services]") === root; },
      load: function (signal, watchedTasks) {
        var url = new URL("/tools-settings/services/operations", window.location.origin);
        watchedTasks.forEach(function (id) { url.searchParams.append("task_id", String(id)); });
        return fetch(url, {signal: signal, headers: {Accept: "application/json"}}).then(function (response) {
          return response.json().then(function (payload) {
            if (!response.ok || !payload.ok || !Array.isArray(payload.operations)) {
              throw new Error(payload.error || "Service progress is unavailable");
            }
            return payload.operations;
          });
        });
      },
      render: renderServiceOperations,
      error: function () { var notice=document.querySelector("[data-np-service-operation]");if(notice){notice.hidden=false;notice.setAttribute("role","alert");notice.textContent="Service progress is unavailable. Check Tasks and refresh before trying the action again.";} }
    });
    var tracker=serviceTracker;
    lifetime(root).addEventListener("abort",function(){tracker.destroy();},{once:true});
    return tracker;
  }

  function loadServiceOperations() {
    var tracker=getServiceTracker();
    return tracker ? tracker.refresh() : Promise.resolve(false);
  }

  function renderServiceOperations(items) {
    var finished=[];
    each("[data-np-service-id]",serviceTrackerRoot,function(row){
      var operation=items.get(row.dataset.npServiceId),summary=row.querySelector(".np-settings-service-menu > summary"),pill=row.querySelector("[data-np-service-state]");
      var progress=row.querySelector("[data-np-service-progress]");
      if(!progress){progress=document.createElement("p");progress.className="np-service-progress";progress.setAttribute("data-np-service-progress","");progress.setAttribute("aria-live","polite");row.appendChild(progress);}
      var presentation=operation ? window.NakpanelServices.serviceProgress(operation) : null,busy=!!(presentation&&presentation.busy);
      row.dataset.npServiceBusy=String(busy);
      if(summary)summary.setAttribute("aria-disabled",String(busy));
      each(".np-settings-service-actions button",row,function(button){button.disabled=busy || button.form.getAttribute("aria-busy")==="true";});
      if(pill){pill.className=busy?"np-pill np-pill-"+presentation.tone:pill.dataset.npServiceBaseClass;pill.textContent=busy?presentation.label:pill.dataset.npServiceBaseText;}
      progress.hidden=!operation;
      if(!operation){delete progress.dataset.renderKey;return;}
      if(operation.status==="succeeded"||operation.status==="failed")finished.push(operation.operation_id+":"+operation.status);
      var renderKey=[operation.operation_id,operation.status,operation.stage,operation.task_id,operation.error].join("|");
      if(progress.dataset.renderKey===renderKey)return;
      progress.dataset.renderKey=renderKey;
      progress.replaceChildren();progress.dataset.tone=presentation.tone;
      var copy=document.createElement("span");copy.textContent=presentation.label+(operation.status==="unknown"?". The request may have been accepted. Check current state before trying again.":operation.error?". "+operation.error:"");progress.appendChild(copy);
      if(Number.isSafeInteger(operation.task_id)&&operation.task_id>0){var link=document.createElement("a");link.href="/activity?tab=tasks&task="+operation.task_id;link.textContent="View task";progress.appendChild(link);}
    });
    var resultKey=finished.sort().join("|");
    if(resultKey && resultKey!==serviceInventoryResult){
      // A snapshot can legitimately remain cached for two minutes. Its
      // operation list must not start another read for the same result.
      serviceInventoryResult=resultKey;
      loadServerInventory();
    }
  }

  function closeServiceMenus(except, restoreFocus) {
    each(".np-settings-service-menu[open]", document, function (menu) {
      if (menu === except) return;
      menu.open = false;
      var summary = menu.querySelector("summary");
      if (summary) {
        summary.setAttribute("aria-expanded", "false");
        if (restoreFocus) summary.focus();
      }
    });
  }

  function pollServerOperation(operationID, status, onSuccess) {
    if (!operationID || !status || !window.fetch) return;
    var signal = lifetime(status);
    var attempts = 0;
    var terminal = {succeeded: true, failed: true, rolled_back: true, cancelled: true};
    function poll() {
      if (signal.aborted || status.isConnected === false) return;
      attempts += 1;
      fetch("/tools-settings/operations/" + encodeURIComponent(operationID), {
        credentials: "same-origin",
        headers: {"Accept": "application/json"}, signal: signal
      }).then(function (response) {
        return response.json().then(function (payload) {
          if (!response.ok || !payload.ok || !payload.operation) throw new Error(payload.error || "Operation status is unavailable");
          return payload.operation;
        });
      }).then(function (operation) {
        if (signal.aborted) return;
        var state = operation.status || "pending";
        status.hidden = false;
        status.textContent = operationID + " · " + state.replace(/_/g, " ") + (operation.error ? " · " + operation.error : "");
        status.setAttribute("role", terminal[state] && state !== "succeeded" ? "alert" : "status");
        if (state === "succeeded" && onSuccess) onSuccess();
        if (!terminal[state] && attempts < 40) later(status, poll, 1500);
        else if (!terminal[state]) status.textContent += ' · Automatic checking paused. Refresh this view to check progress; do not submit the operation again.';
      }).catch(function () {
        if (signal.aborted || status.isConnected === false) return;
        if (attempts < 10) return later(status, poll, 2000);
        status.hidden = false;
        status.setAttribute("role", "alert");
        status.textContent = operationID + " · Could not confirm the outcome. Check Activity before submitting another operation.";
      });
    }
    later(status, poll, 600);
  }

  function submitServerAdminForm(form, submitter) {
    if (form.isConnected === false || form.getAttribute("aria-busy") === "true") return;
    var origin = form.closest("#main-content") || form;
    var pageSignal = lifetime(origin);
    function currentPage() { return !pageSignal.aborted && origin.isConnected !== false; }
    var status = formStatus(form);
    var data = new FormData(form);
    if (submitter && submitter.name) data.set(submitter.name, submitter.value);
    var serviceID = data.get("service_id");
    var tracker = getServiceTracker();
    if (tracker) tracker.pending(serviceID, data.get("action"));
    setFormBusy(form, true);
    if (status) {
      status.hidden = false;
      status.setAttribute("role", "status");
      status.textContent = "Submitting operation...";
    }
    return fetch(form.getAttribute("action") || form.action, {
      method: "POST",
      body: new URLSearchParams(data),
      credentials: "same-origin",
      headers: {
        "Accept": "application/json",
        "Content-Type": "application/x-www-form-urlencoded; charset=UTF-8",
        "X-Nakpanel-CSRF": csrfToken()
      }
    }).then(async function (response) {
      var payload = null;
      try {
        payload = await response.json();
      } catch (_) {}
      if (!response.ok || !payload || !payload.ok) {
        var error = new Error((payload && payload.error) || "Operation failed");
        error.status = response.status;
        throw error;
      }
      return payload;
    }).then(function (payload) {
      if (currentPage()) {
        var operationID = payload.operation_id || (payload.result && payload.result.operation_id);
        if (status) status.textContent = operationID ? "Service change started. Progress appears in Activity and in the service row." : "Service change accepted.";
        if (status && status.hasAttribute("data-np-extension-status") && operationID) {
          status.textContent = "APCu change started. Refresh this page when it finishes. ";
          if (payload.result && Number.isSafeInteger(payload.result.task_id) && payload.result.task_id > 0) {
            var taskLink = document.createElement("a");
            taskLink.href = "/activity?tab=tasks&task=" + payload.result.task_id;
            taskLink.textContent = "View task";
            status.appendChild(taskLink);
          }
        }
        if (tracker) {
          tracker.accept(serviceID, payload.result);
          tracker.refresh();
        }
      }
      document.dispatchEvent(new CustomEvent("np:operations-refresh"));
    }).catch(function (error) {
      if (!currentPage()) return;
      if (tracker) {
        tracker.reject(serviceID, [400,401,403,404,405,409,413,415,422,428,429].indexOf(error.status) !== -1);
        tracker.refresh();
      }
      var authorization = error.status === 428 && document.querySelector(".np-service-auth-details");
      if (authorization) {
        authorization.open = true;
        var password = authorization.querySelector('input[type="password"]');
        if (password) password.focus();
      }
      if (status) {
        status.hidden = false;
        status.setAttribute("role", "alert");
        status.textContent = error.message;
      }
    }).then(function () {
      clearSensitiveInputs(form);
      setFormBusy(form, false);
      if (tracker) tracker.render();
    });
  }

  function loadServerJournal(form) {
    var target = document.querySelector("[data-np-journal-entries]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    form = form || document.querySelector("[data-np-journal-filter]");
    if (!form) return;
    var status = document.querySelector("[data-np-journal-state]");
    var params = new URLSearchParams(new FormData(form));
    var request = target.dataset.request = String(Number(target.dataset.request || 0) + 1);
    if (status) status.textContent = "";
    replaceTableWithMessage(target, 4, "Loading entries…");
    fetch("/tools-settings/journal?" + params.toString(), {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted || target.dataset.request !== request) return;
        if (!response.ok || !payload.ok || !payload.result) throw new Error(payload.error || "Journal is unavailable");
        return payload.result;
      });
    }).then(function (result) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      target.replaceChildren();
      (result.entries || []).forEach(function (entry) {
        var row = document.createElement("tr");
        [
          ui.format.time(entry.timestamp),
          entry.source_id || "unknown",
          String(entry.priority),
          entry.message || ""
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["Time", "Source", "Priority", "Message"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        target.appendChild(row);
      });
      if (!target.children.length) {
        var source = form.elements.source.selectedOptions[0].textContent;
        var range = form.elements.hours.selectedOptions[0].textContent.toLowerCase();
        replaceTableWithMessage(target, 4, "No entries for " + source + " in the " + range + ". Try a wider time window or a different source.");
      }
      if (status) status.textContent = logCount(result);
    }).catch(function (error) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      replaceTableWithMessage(target, 4, error.message || "Journal entries could not be loaded.");
    });
  }

  function logCount(result) {
    var count = (result.entries || []).length;
    return count ? count + (count === 1 ? " entry" : " entries") + (result.truncated ? " · Results truncated" : "") : "";
  }

  function renderServerUpdates(state, dryRun, inventoryID) {
    var target = document.querySelector("[data-np-update-packages]");
    if (!target) return;
    var badge = document.querySelector("[data-np-update-state]");
    var summary = document.querySelector("[data-np-update-summary]");
    var packages = state.packages || [];
    var identity = document.querySelector('[data-np-update-install-form] input[name="inventory_id"]');
    if (identity) identity.value = inventoryID || "";
    var typedConfirmation = document.querySelector('[data-np-update-install-form] input[name="confirmation"]');
    if (typedConfirmation) typedConfirmation.value = "";
    var phpNotice = document.querySelector("[data-np-update-php]");
    var runtimeCount = packages.filter(function (item) { return !!item.maintenance; }).length;
    if (phpNotice) phpNotice.hidden = !runtimeCount;
    var lastRefresh = state.last_refresh_at ? new Date(state.last_refresh_at) : null;
    var indexAge = lastRefresh ? Date.now() - lastRefresh.getTime() : NaN;
    var repositoryFresh = !state.last_error && indexAge >= 0 && indexAge <= 24 * 60 * 60 * 1000;
    if (badge) {
      badge.textContent = packages.length ? "updates available" : (repositoryFresh ? "up to date" : "inventory stale");
      badge.className = "np-pill " + (packages.length ? "np-pill-pend" : (repositoryFresh ? "np-pill-ok" : "np-pill-susp"));
    }
    var setUpdateText = function (selector, value) {
      var element = document.querySelector(selector);
      if (element) element.textContent = value;
    };
    setUpdateText("[data-np-php-update-count]", runtimeCount + (runtimeCount === 1 ? " PHP package requires review" : " PHP packages require review"));
    setUpdateText("[data-np-update-security]", String(Number(state.security_count || 0)));
    setUpdateText("[data-np-update-standard]", String(Number(state.normal_count || 0)));
    setUpdateText("[data-np-update-reboot]", state.reboot_required ? "Required" : "Not required");
    setUpdateText("[data-np-update-freshness]", repositoryFresh ? "Current" : "Stale");
    var checked = state.checked_at ? new Date(state.checked_at) : null;
    var times = [];
    if (checked && !isNaN(checked.getTime())) times.push("Inventory checked " + ui.format.time(checked));
    times.push(lastRefresh && lastRefresh.getFullYear() > 1 ? "Repository data from " + ui.format.time(lastRefresh) : "Repository date unavailable");
    setUpdateText("[data-np-update-checked]", times.join(" · "));
    each("[data-np-update-list]", document, function (node) { node.hidden = !packages.length; });
    var eligible = packages.filter(function (item) { return item.name && !item.held && !item.maintenance; });
    target.dataset.eligible = String(eligible.length);
    var approval = document.querySelector("[data-np-update-approval]");
    if (approval) approval.hidden = !eligible.length;
    if (summary) {
      summary.textContent = eligible.length
        ? eligible.length + " eligible · " + (packages.length - eligible.length) + " excluded. Simulation covers all eligible packages."
        : packages.length ? "No packages can be installed through this form." : repositoryFresh ? "No package updates available." : "Refresh the server’s repository data to check for updates.";
      if (state.automatic_policy && state.automatic_policy !== "unknown") summary.textContent += " Automatic policy " + state.automatic_policy + ".";
    }
    target.replaceChildren();
    packages.forEach(function (item) {
      var row = document.createElement("tr");
      var updateClass = item.maintenance ? "runtime" : item.held ? "held" : (item.security ? "security" : "standard");
      row.dataset.updateName = (item.name || "").toLowerCase();
      row.dataset.updateClass = updateClass;
      var selectCell = document.createElement("td");
      selectCell.dataset.label = "Select";
      var select = document.createElement("input");
      select.type = "checkbox";
      select.name = "package_names";
      select.value = item.name || "";
      select.setAttribute("form", "np-update-install-form");
      select.setAttribute("aria-label", "Select " + (item.name || "package"));
      select.disabled = !item.name || item.held || !!item.maintenance;
      selectCell.appendChild(select);
      row.appendChild(selectCell);
      var packageCell = document.createElement("td");
      packageCell.dataset.label = "Package";
      var packageName = document.createElement("strong");
      packageName.textContent = item.name || "Unknown";
      packageCell.appendChild(packageName);
      if (item.origin) {
        var origin = document.createElement("small");
        origin.textContent = item.origin;
        packageCell.appendChild(document.createElement("br"));
        packageCell.appendChild(origin);
      }
      row.appendChild(packageCell);
      [item.current || "Not reported", item.candidate || "Not reported"].forEach(function (value, index) {
        var cell = document.createElement("td");
        cell.dataset.label = index === 0 ? "Current" : "Candidate";
        var code = document.createElement("code");
        code.textContent = value;
        cell.appendChild(code);
        row.appendChild(cell);
      });
      var classCell = document.createElement("td");
      classCell.dataset.label = "Class";
      var classPill = document.createElement("span");
      classPill.className = "np-update-class is-" + updateClass;
      classPill.textContent = item.maintenance ? item.maintenance : item.held ? "Held" : (item.security ? "Security" : "Standard");
      classCell.appendChild(classPill);
      row.appendChild(classCell);
      target.appendChild(row);
    });
    var operation = document.querySelector("[data-np-update-operation]");
    if (dryRun && operation) {
      operation.hidden = false;
      operation.textContent = "Simulation completed. No packages were installed.";
    } else if (operation) {
      operation.hidden = true;
      operation.textContent = "";
    }
    var securityOnly = document.querySelector('[data-np-update-install-form] input[name="security_only"]');
    if (securityOnly) {
      securityOnly.checked = false;
      securityOnly.disabled = !eligible.some(function (item) { return item.security; });
    }
    filterServerUpdates();
    updateInstallSelection();
  }

  function updateUpdateSelectAll() {
    var selectAll = document.querySelector("[data-np-update-select-all]");
    if (!selectAll) return;
    var visible = Array.prototype.filter.call(
      document.querySelectorAll('[data-np-update-packages] input[name="package_names"]:not(:disabled)'),
      function (input) { return !input.closest("tr").hidden; }
    );
    var selected = visible.filter(function (input) { return input.checked; }).length;
    selectAll.checked = visible.length > 0 && selected === visible.length;
    selectAll.indeterminate = selected > 0 && selected < visible.length;
    selectAll.disabled = visible.length === 0;
  }

  function filterServerUpdates() {
    var target = document.querySelector("[data-np-update-packages]");
    if (!target) return;
    var search = document.querySelector("[data-np-update-search]");
    var filter = document.querySelector("[data-np-update-filter]");
    var query = search ? search.value.trim().toLowerCase() : "";
    var selectedClass = filter ? filter.value : "all";
    var visible = 0;
    each("tr[data-update-name]", target, function (row) {
      var matchesQuery = !query || row.dataset.updateName.indexOf(query) !== -1;
      var matchesClass = selectedClass === "all" || row.dataset.updateClass === selectedClass;
      row.hidden = !(matchesQuery && matchesClass);
      if (!row.hidden) visible += 1;
    });
    var count = document.querySelector("[data-np-update-visible-count]");
    if (count) count.textContent = visible + (visible === 1 ? " package shown" : " packages shown");
    var empty = document.querySelector("[data-np-update-empty]");
    if (empty) empty.hidden = visible !== 0 || !target.querySelector("tr[data-update-name]");
    updateUpdateSelectAll();
  }

  function updateInstallSelection() {
    var form = document.querySelector("[data-np-update-install-form]");
    var button = form && form.querySelector("[data-np-update-install]");
    if (!form || !button || form.getAttribute("aria-busy") === "true") return;
    var selected = Array.from(document.querySelectorAll('input[name="package_names"][form="np-update-install-form"]:checked:not(:disabled)'));
    var count = selected.length;
    var names = selected.map(function (input) { return input.value; }).join(", ");
    button.disabled = !count;
    form.querySelector("[data-np-update-selected-count]").textContent = count + (count === 1 ? " package selected" : " packages selected");
    form.querySelector("[data-np-update-review]").textContent = names || "Select packages above to review them here.";
    button.textContent = count ? "Install " + count + (count === 1 ? " update" : " updates") : "Install updates";
    button.setAttribute("data-np-confirm", "Install " + count + (count === 1 ? " package" : " packages") + " from your review? Services may restart.");
    updateUpdateSelectAll();
  }

  function loadServerUpdates(dryRun, simulationComplete) {
    var target = document.querySelector("[data-np-update-packages]");
    if (!target || !window.fetch) return Promise.resolve(false);
    var pageSignal = lifetime(target);
    var operation = document.querySelector("[data-np-update-operation]");
    var button = document.querySelector("[data-np-update-dry-run]");
    var refresh = document.querySelector("[data-np-update-refresh]");
    var request = {
      method: dryRun ? "POST" : "GET",
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    };
    if (dryRun) request.headers["X-Nakpanel-CSRF"] = csrfToken();
    if (button) button.disabled = true;
    if (refresh) refresh.disabled = true;
    if (operation) {
      operation.hidden = false;
      operation.setAttribute("role", "status");
      operation.textContent = dryRun ? "Running package simulation…" : "Loading update inventory…";
    }
    return fetch(dryRun ? "/tools-settings/updates/dry-run" : "/tools-settings/updates/inventory", request)
      .then(function (response) {
        if (pageSignal.aborted) return;
        return response.json().then(function (payload) {
          if (pageSignal.aborted) return;
          if (!response.ok || !payload.ok || (!payload.updates && !payload.operation_id)) throw new Error(payload.error || "Update inventory is unavailable");
          return payload;
        });
      })
      .then(function (payload) {
        if (pageSignal.aborted) return;
        if (payload.operation_id) {
          if (operation) {
            operation.hidden = false;
            operation.textContent = payload.operation_id + " · simulation queued";
          }
          pollServerOperation(payload.operation_id, operation, function () { loadServerUpdates(false, true); });
          return true;
        }
        renderServerUpdates(payload.updates, simulationComplete, payload.inventory_id);
        if (dryRun && operation) {
          operation.hidden = false;
          operation.textContent = "No eligible packages remained to simulate.";
        }
        return true;
      })
      .catch(function (error) {
        if (pageSignal.aborted) return;
        if (operation) { operation.hidden = false; operation.setAttribute("role", "alert"); operation.textContent = error.message; }
        if (!dryRun) {
          target.dataset.eligible = "0";
          target.replaceChildren();
          each("[data-np-update-php], [data-np-update-approval], [data-np-update-list]", document, function (node) { node.hidden = true; });
          each("[data-np-update-security], [data-np-update-standard], [data-np-update-reboot], [data-np-update-freshness]", document, function (node) { node.textContent = "—"; });
          each("[data-np-update-summary], [data-np-update-checked]", document, function (node) { node.textContent = "Refresh the inventory to try again."; });
          filterServerUpdates();
          var security = document.querySelector('[data-np-update-install-form] input[name="security_only"]');
          if (security) security.disabled = true;
          updateInstallSelection();
        }
        var badge = document.querySelector("[data-np-update-state]");
        if (badge) { badge.textContent = "unavailable"; badge.className = "np-pill np-pill-fail"; }
        return false;
      })
      .then(function (success) {
        if (pageSignal.aborted) return;
        if (button) button.disabled = !(Number(target.dataset.eligible) > 0);
        if (refresh) refresh.disabled = false;
        return success;
      });
  }

  function databaseActionForm(database) {
    var actions = document.getElementById("database-actions").content.cloneNode(true);
    var base = "/tools-settings/databases/" + database.id + "/";
    var trigger = actions.querySelector("[data-np-db-trigger]");
    var menu = actions.querySelector("[popover]");
    menu.id = "db-actions-" + database.id;
    trigger.setAttribute("popovertarget", menu.id);
    trigger.setAttribute("aria-label", "Actions for " + database.name);
    actions.querySelector("form").action = base + "check";
    actions.querySelector("form button").setAttribute("aria-label", "Check tables in " + database.name);
    each("[data-np-db-edit]", menu, function (button) {
      button.addEventListener("click", function () {
        menu.hidePopover();
        var action = button.dataset.npDbEdit;
        var dialog = document.getElementById("db-edit-" + action);
        var form = dialog.querySelector("[data-np-database-form]");
        if (form.getAttribute("aria-busy") === "true") return;
        form.reset();
        form.action = base + action;
        dialog.querySelector("[data-np-db-target]").textContent =
          "Database " + database.name + " · Principal " + database.principal;
        dialog.querySelector("[data-np-operation-error]").hidden = true;
        openDialog(dialog.id, trigger);
      });
    });
    return actions;
  }

  // CHECK TABLE can report several messages per table, including a warning
  // followed by a status. A successful HTTP response alone is not a clean check.
  function showDatabaseCheck(status, result) {
    var checks = Array.isArray(result.checks) ? result.checks : [];
    var tables = new Set(), review = new Set();
    checks.forEach(function (item) {
      tables.add(item.table);
      if (item.status !== "status" || item.message !== "OK") review.add(item.table);
    });
    status.setAttribute("role", review.size ? "alert" : "status");
    status.textContent = !tables.size ? "No tables were checked." :
      tables.size + (tables.size === 1 ? " table checked." : " tables checked.") +
      (review.size ? " Review " + Array.from(review).slice(0, 3).join(", ") +
        (review.size > 3 ? " and " + (review.size - 3) + " more." : ".") : " No issues reported.");
  }

  function loadDatabaseAdmin() {
    var target = document.querySelector("[data-np-database-rows]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    var state = document.querySelector("[data-np-database-state]");
    var summary = document.querySelector("[data-np-database-summary]");
    var refresh = document.querySelector("[data-np-database-refresh]");
    var request = target.dataset.request = String(Number(target.dataset.request || 0) + 1);
    function current() { return !pageSignal.aborted && target.dataset.request === request; }
    if (refresh) refresh.disabled = true;
    fetch("/tools-settings/databases/status", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok || !payload.database_admin) throw new Error(payload.error || "Database administration is unavailable");
        return payload.database_admin;
      });
    }).then(function (snapshot) {
      if (!current()) return;
      var server = snapshot.server || {};
      if (state) {
        state.textContent = server.available ? "available" : "unavailable";
        state.className = "np-pill " + (server.available ? "np-pill-ok" : "np-pill-fail");
      }
      if (summary) {
        var connections = Number(server.connections || 0), threads = Number(server.threads || 0);
        summary.textContent = (server.version || "MariaDB") + " · " + connections + (connections === 1 ? " connection" : " connections") +
          " · " + threads + (threads === 1 ? " thread." : " threads.");
      }
      target.replaceChildren();
      (snapshot.databases || []).forEach(function (database) {
        var row = document.createElement("tr");
        [
          database.name || "Unknown",
          database.principal || "Unknown",
          ui.format.state(database.status),
          database.inspection_error || (database.database_exists && database.principal_exists ? "Database and principal present" : "Review required")
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["Database", "Principal", "Tracked state", "Live state"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        var actions = document.createElement("td");
        actions.dataset.label = "Actions";
        actions.appendChild(databaseActionForm(database));
        row.appendChild(actions);
        target.appendChild(row);
      });
      if (!target.children.length) replaceTableWithMessage(target, 5, "No MariaDB databases are tracked.");
      prepareForms(document);
    }).catch(function (error) {
      if (!current()) return;
      if (state) { state.textContent = "unavailable"; state.className = "np-pill np-pill-fail"; }
      if (summary) summary.textContent = error.message;
      replaceTableWithMessage(target, 5, "Database administration could not be loaded.");
    }).finally(function () {
      if (current() && refresh) refresh.disabled = false;
    });
  }

  function submitPhase26Form(form, statusSelector, submitter) {
    if (form.getAttribute('aria-busy') === 'true') return;
    var check = form.matches("[data-np-database-form]") && form.closest(".np-db-actions");
    var status = check ? check.querySelector("[data-np-check-result]") : document.querySelector(statusSelector);
    var dialog = form.closest("dialog");
    var errorNotice = dialog && dialog.querySelector("[data-np-operation-error]");
    if (errorNotice) errorNotice.hidden = true;
    var pageSignal = lifetime(form);
    var data = new URLSearchParams(new FormData(form));
    setFormBusy(form, true);
    if (status) { status.hidden = false; status.setAttribute("role", "status"); status.textContent = check ? "Checking tables…" : "Submitting operation…"; }
    // A named "action" field shadows HTMLFormElement.action on the power form.
    fetch(form.getAttribute("action"), {
      method: "POST",
      body: data,
      credentials: "same-origin",
      headers: {"Accept": "application/json", "X-Nakpanel-CSRF": csrfToken()}
    }).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok || !payload.ok) throw Object.assign(new Error(payload.error || "Operation failed"), {status: response.status});
        return payload;
      });
    }).then(function (payload) {
      if (pageSignal.aborted) return;
      if (check) return showDatabaseCheck(status, payload.result || {});
      var operationID = payload.operation_id || (payload.result && payload.result.operation_id);
      if (status) status.textContent = operationID ? "Started. Progress appears in Activity." : "Operation completed.";
      if (operationID) {
        pollServerOperation(operationID, status, form.matches("[data-np-database-form]") ? loadDatabaseAdmin : (form.matches("[data-np-update-install-form]") ? function () { loadServerUpdates(false); } : null));
      } else if (form.matches("[data-np-database-form]")) {
        later(form, loadDatabaseAdmin, 500);
      }
      if (dialog && dialog.open) closeDialog(dialog);
    }).catch(function (error) {
      if (pageSignal.aborted) return;
      if (error.status === 428 && (!dialog || dialog.open)) {
        var scope = dialog || form.closest("section");
        var password = scope && scope.querySelector('[data-np-reauth-form] input[name="password"]');
        if (password) {
          var details = password.closest("details");
          if (details) details.open = true;
          password.focus();
          error.message = "Confirm your administrator password, then review and submit the change again.";
          var prompt = scope.querySelector("[data-np-reauth-status]");
          if (prompt) {
            if (status) status.hidden = true;
            prompt.hidden = false;
            prompt.textContent = error.message;
            prompt.setAttribute("role", "alert");
            return;
          }
        }
      }
      if (errorNotice && dialog.open) {
        errorNotice.hidden = false;
        errorNotice.textContent = error.message;
      }
      if (status) {
        status.setAttribute("role", "alert");
        status.textContent = error.message;
      }
    }).then(function () {
      if (pageSignal.aborted) return;
      clearSensitiveInputs(form);
      setFormBusy(form, false);
      updateInstallSelection();
    });
  }

  // Reboot and shutdown share one dialog; its wording follows the action.
  function openPowerDialog(trigger) {
    var action = trigger.getAttribute("data-np-power-action");
    var hostname = trigger.closest("[data-np-settings-inventory]").dataset.host;
    if (action === "shutdown" && !hostname) {
      var status = document.querySelector("[data-np-power-operation]");
      if (status) {
        status.hidden = false;
        status.textContent = "Current hostname inventory is required before shutdown can be confirmed.";
      }
      return;
    }
    var dialog = document.getElementById("host-power-dialog");
    var form = dialog && dialog.querySelector("[data-np-power-form]");
    if (!form) return;
    form.querySelector('input[name="action"]').value = action;
    var title = dialog.querySelector("[data-np-power-title]");
    var copy = dialog.querySelector("[data-np-power-copy]");
    var error = dialog.querySelector("[data-np-operation-error]");
    if (error) error.hidden = true;
    var confirmation = form.querySelector("[data-np-power-confirmation]");
    var oob = form.querySelector("[data-np-power-oob]");
    var expected = action === "shutdown" ? hostname : "REBOOT";
    var verb = action === "shutdown" ? "Shut down" : "Reboot";
    if (title) title.textContent = verb + " " + (hostname || "this host") + "?";
    if (copy) copy.textContent = (action === "shutdown" ? "All services will stay offline until powered on externally." : "All services will be interrupted.") + " After authorization, type " + expected + " to confirm.";
    form.querySelector('button[type="submit"]').textContent = verb + " host";
    if (confirmation) {
      confirmation.value = "";
      confirmation.placeholder = expected;
    }
    if (oob) oob.hidden = action !== "shutdown";
    var oobInput = oob && oob.querySelector("input");
    if (oobInput) {
      oobInput.checked = false;
      oobInput.required = action === "shutdown";
    }
    openDialog("host-power-dialog", trigger);
  }

  document.addEventListener("click", function (event) {
    var summary = event.target.closest(".np-settings-service-menu > summary");
    if (summary && summary.getAttribute("aria-disabled") === "true") {
      event.preventDefault();
      return;
    }
    closeServiceMenus(summary ? summary.parentElement : null, false);
    if (event.target.closest("[data-np-update-dry-run]")) {
      event.preventDefault();
      loadServerUpdates(true);
    }
    var power = event.target.closest("[data-np-power-action]");
    if (power) {
      event.preventDefault();
      openPowerDialog(power);
    }
  });

  document.addEventListener("change", function (event) {
    var target = event.target, packages = '[data-np-update-packages] input[name="package_names"]:not(:disabled)';
    if (target.matches('[data-np-update-install-form] input[name="security_only"]')) {
      each(packages, document, function (input) {
        input.checked = target.checked && input.closest("tr").dataset.updateClass === "security";
      });
      updateInstallSelection();
    }
    if (target.matches('input[name="package_names"][form="np-update-install-form"], [data-np-update-select-all]')) {
      document.querySelector('[data-np-update-install-form] input[name="security_only"]').checked = false;
      if (target.matches("[data-np-update-select-all]")) {
        each(packages, document, function (input) {
          if (!input.closest("tr").hidden) input.checked = target.checked;
        });
      }
      updateInstallSelection();
    }
    if (target.matches("[data-np-update-filter]")) filterServerUpdates();
  });

  document.addEventListener("input", function (event) {
    if (event.target.matches("[data-np-update-search]")) filterServerUpdates();
  });

  document.addEventListener("submit", function (event) {
    var form = event.target.closest("[data-np-journal-filter], [data-np-service-form], [data-np-database-form], [data-np-update-install-form], [data-np-power-form]");
    if (!form) return;
    event.preventDefault();
    if (form.matches("[data-np-journal-filter]")) loadServerJournal(form);
    else if (form.matches("[data-np-service-form]")) submitServerAdminForm(form, event.submitter);
    else submitPhase26Form(form, form.matches("[data-np-database-form]") ? "[data-np-database-operation]" : form.matches("[data-np-power-form]") ? "[data-np-power-operation]" : "[data-np-update-operation]", event.submitter);
  });

  document.addEventListener("keydown", function (event) {
    if (event.key === "Escape") {
      if (!event.defaultPrevented && !document.querySelector("dialog[open]")) closeServiceMenus(null, true);
      return;
    }
    var menu = event.target.closest && event.target.closest(".np-settings-service-menu");
    if (!menu || kit.dialogs.top() || ["ArrowDown", "ArrowUp", "Home", "End"].indexOf(event.key) === -1) return;
    event.preventDefault();
    closeServiceMenus(menu, false);
    menu.open = true;
    var commands = Array.prototype.slice.call(menu.querySelectorAll("button:not(:disabled)"));
    var at = commands.indexOf(event.target);
    var next = event.key === "End" || at < 0 && event.key === "ArrowUp" ? commands.length - 1 : event.key === "Home" || at < 0 ? 0 : (at + (event.key === "ArrowUp" ? -1 : 1) + commands.length) % commands.length;
    if (commands[next]) commands[next].focus();
  });

  document.addEventListener("np:operations-updated", loadServiceOperations);
  document.addEventListener("nakpanel:operations-update", loadServiceOperations);

  ui.server = {poll: pollServerOperation, logCount: logCount};
  kit.start(function (root) {
    mountEach("[data-np-settings-search]", root, function (search) {
      var page = search.closest(".np-settings-page");
      var clear = page.querySelector("[data-np-settings-clear]");
      var signal = lifetime(search);
      // The fragment belongs to this history entry, so Back restores both
      // the filter and the router's scroll position without a server request.
      search.value = new URLSearchParams(window.location.hash.slice(1)).get("find") || "";
      filterSettings(search.value);
      function update() {
        filterSettings(search.value);
        var url = new URL(window.location.href);
        url.hash = search.value ? new URLSearchParams({find:search.value}).toString() : "";
        window.history.replaceState(window.history.state, "", url);
      }
      search.addEventListener("input", update, {signal:signal});
      clear.addEventListener("click", function () { search.value = ""; update(); search.focus(); }, {signal:signal});
    });
    mountEach("[data-np-service-refresh]", root, function (button) {
      button.addEventListener("click", function () {
        var label = button.querySelector("[data-np-service-refresh-label]");
        button.disabled = true;
        if (label) label.textContent = "Refreshing…";
        loadServerInventory(true).then(function (fresh) {
          if(!fresh){if(label)label.textContent="Try again";return;}
          if (!document.querySelector("[data-np-focus-services]")) {
            if (label) label.textContent = "Refresh";
            return;
          }
          return loadServiceOperations().then(function(checked){
            if(checked && serviceTracker && serviceTracker.clearUncertain()){
              var notice=document.querySelector("[data-np-service-operation]");
              if(notice){notice.hidden=false;notice.textContent="Current service state checked. The earlier request may have completed; review Tasks before choosing another action.";}
            }
          if (label) label.textContent = "Refreshed";
          later(button, function () {
            if (label) label.textContent = "Refresh";
          }, 1200);
          });
        }, function () {
          if (label) label.textContent = "Try again";
        }).then(function () {
          button.disabled = false;
        });
      });
    });
    mountEach("[data-np-update-refresh]", root, function (button) {
      button.addEventListener("click", function () {
        var label = button.querySelector("[data-np-update-refresh-label]");
        if (label) label.textContent = "Refreshing…";
        loadServerUpdates(false).then(function (success) {
          if (label) label.textContent = success ? "Inventory refreshed" : "Try again";
          if (success) later(button, function () { label.textContent = "Refresh inventory"; }, 1200);
        });
      });
    });
    if (!document.querySelector("[data-np-components]")) {
      mountEach("[data-np-settings-inventory]", root, function () { loadServerInventory(); });
    }
    mountEach("[data-np-journal-entries]", root, function () { loadServerJournal(); });
    mountEach("[data-np-update-packages]", root, function () { loadServerUpdates(false); });
    mountEach("[data-np-database-rows]", root, function () { loadDatabaseAdmin(); });
    mountEach("[data-np-database-refresh]", root, function (button) {
      button.addEventListener("click", loadDatabaseAdmin);
    });
  });
})();
