/* Server health figures on Home. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var lifetime = kit.lifetime, mountEach = kit.mountEach;

  function formatPulseUptime(seconds) {
    var total = Math.floor(Number(seconds || 0));
    if (!(total > 0)) return "Unknown";
    var days = Math.floor(total / 86400);
    var hours = Math.floor((total % 86400) / 3600);
    var mins = Math.floor((total % 3600) / 60);
    if (days > 0) return days + "d " + hours + "h";
    if (hours > 0) return hours + "h " + mins + "m";
    if (mins === 0) mins = 1;
    return mins + "m";
  }

  function setPulseMeter(meter, pct) {
    if (!meter) return;
    var clamped = Math.max(0, Math.min(100, Math.round(pct)));
    if (meter.style) meter.style.width = clamped + "%";
    if (typeof meter.value === "number") meter.value = clamped;
    meter.setAttribute("aria-valuenow", String(clamped));
  }

  function pulseServiceEntry(item, isPHP) {
    if (!item) return null;
    if (isPHP) {
      var phpID = String(item.service_id || (item.version ? "php-" + item.version : item.id) || "").toLowerCase().trim();
      var phpRaw = String(item.state || "").toLowerCase().trim();
      var phpPill = "np-pill-pend";
      var phpState = "Stopped";
      if (phpRaw === "active" || phpRaw === "running" || phpRaw === "ready") {
        phpPill = "np-pill-ok";
        phpState = "Running";
      } else if (phpRaw === "failed" || phpRaw === "degraded") {
        phpPill = "np-pill-fail";
        phpState = phpRaw === "degraded" ? "Degraded" : "Failed";
      } else if (phpRaw === "unavailable") {
        phpPill = "np-pill-pend";
        phpState = "Unavailable";
      } else if (phpRaw && phpRaw !== "stopped" && phpRaw !== "inactive") {
        phpState = item.state;
      }
      return {
        id: phpID,
        altId: item.version ? ("php-" + String(item.version).trim()).toLowerCase() : "",
        label: item.version ? "PHP " + item.version : (item.id || phpID || "PHP"),
        state: phpState,
        pillClass: phpPill
      };
    }
    var svcID = String(item.id || "").toLowerCase().trim();
    var rawState = String(item.active_state || "").toLowerCase().trim();
    var res = String(item.result || "").toLowerCase().trim();
    var pillClass = "np-pill-pend";
    var state = "Stopped";
    if (!item.available) {
      pillClass = "np-pill-pend";
      state = "Unavailable";
    } else if ((res && res !== "success") || rawState === "failed" || rawState === "degraded") {
      pillClass = "np-pill-fail";
      state = rawState === "degraded" ? "Degraded" : "Failed";
    } else if (rawState === "active" || rawState === "running" || rawState === "ready") {
      pillClass = "np-pill-ok";
      state = "Running";
    } else if (rawState && rawState !== "inactive" && rawState !== "stopped") {
      state = item.active_state;
    }
    return {
      id: svcID,
      altId: "",
      label: item.display_name || item.id || "service",
      state: state,
      pillClass: pillClass
    };
  }

  function loadCockpitPulse(pulse) {
    if (!pulse || !window.fetch) return;
    var signal = lifetime(pulse);
    var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : fetch;
    fetchFn("/tools-settings/inventory", {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal: signal
    })
      .then(function (response) { return response.json(); })
      .then(function (payload) {
        if (signal.aborted || pulse.isConnected === false) return;
        var inv = payload && payload.inventory;
        if (!inv) return;

        var hostEl = pulse.querySelector("[data-np-pulse-host]");
        if (hostEl) {
          var hostParts = [];
          if (inv.hostname) hostParts.push(inv.hostname);
          if (inv.operating_system) hostParts.push(inv.operating_system);
          var hostText = hostParts.length ? hostParts.join(" · ") : "Host telemetry";
          if (payload.cached === true) hostText += " · cached";
          hostEl.textContent = hostText;
        }

        var load1 = Array.isArray(inv.load_average) && inv.load_average.length ? Number(inv.load_average[0]) : null;
        var cpus = Number(inv.cpu_count || 1);
        var cpuEl = pulse.querySelector("[data-np-pulse-cpu]");
        if (cpuEl) cpuEl.textContent = load1 !== null ? (load1.toFixed(2) + (inv.cpu_count ? " (" + inv.cpu_count + " CPU)" : "")) : "Unavailable";
        if (load1 !== null) setPulseMeter(pulse.querySelector("[data-np-pulse-cpu-meter]"), (load1 / Math.max(1, cpus)) * 100);

        var mem = inv.memory || {};
        var memTotal = Number(mem.total_bytes || 0);
        var memAvail = Number(mem.available_bytes || 0);
        var memUsed = Math.max(0, memTotal - memAvail);
        var memPct = memTotal > 0 ? Math.max(0, Math.min(100, Math.round((memUsed / memTotal) * 100))) : 0;
        var ramEl = pulse.querySelector("[data-np-pulse-ram]");
        var ramDetailEl = pulse.querySelector("[data-np-pulse-ram-detail]");
        if (ramEl && memTotal > 0) ramEl.textContent = memPct + "%";
        if (ramDetailEl && memTotal > 0) ramDetailEl.textContent = ui.format.size(memUsed) + " of " + ui.format.size(memTotal);
        if (memTotal > 0) setPulseMeter(pulse.querySelector("[data-np-pulse-ram-meter]"), memPct);

        var fsList = Array.isArray(inv.filesystems) ? inv.filesystems : [];
        var rootFS = fsList.find(function (fs) { return fs && fs.mountpoint === "/"; }) || fsList[0];
        if (rootFS && Number(rootFS.total_bytes || 0) > 0) {
          var diskTotal = Number(rootFS.total_bytes);
          var diskUsed = Math.max(0, diskTotal - Number(rootFS.available_bytes || 0));
          var diskPct = Math.max(0, Math.min(100, Math.round((diskUsed / diskTotal) * 100)));
          var diskEl = pulse.querySelector("[data-np-pulse-disk]");
          var diskDetailEl = pulse.querySelector("[data-np-pulse-disk-detail]");
          if (diskEl) diskEl.textContent = diskPct + "%";
          if (diskDetailEl) diskDetailEl.textContent = ui.format.size(diskUsed) + " of " + ui.format.size(diskTotal);
          setPulseMeter(pulse.querySelector("[data-np-pulse-disk-meter]"), diskPct);
        }

        var uptimeEl = pulse.querySelector("[data-np-pulse-uptime]");
        if (uptimeEl) uptimeEl.textContent = formatPulseUptime(inv.uptime_seconds);

        var statusEl = pulse.querySelector("[data-np-pulse-status]");
        if (statusEl) {
          var st = String(inv.status || "unknown").toLowerCase();
          statusEl.textContent = ui.format.state(st);
          statusEl.className = "np-pill " + (st === "healthy" || st === "ready" ? "np-pill-ok" : (st === "critical" || st === "degraded" ? "np-pill-fail" : "np-pill-pend"));
        }

        var services = Array.isArray(inv.services) ? inv.services : [];
        var phpHandlers = Array.isArray(inv.php_handlers) ? inv.php_handlers : [];
        var merged = [];
        var byID = {};
        services.forEach(function (svc) {
          var entry = pulseServiceEntry(svc, false);
          if (!entry) return;
          merged.push(entry);
          if (entry.id) byID[entry.id] = entry;
        });
        phpHandlers.forEach(function (handler) {
          var entry = pulseServiceEntry(handler, true);
          if (!entry) return;
          if (!byID[entry.id] && (!entry.altId || !byID[entry.altId])) merged.push(entry);
          if (entry.id && !byID[entry.id]) byID[entry.id] = entry;
          if (entry.altId && !byID[entry.altId]) byID[entry.altId] = entry;
        });

        var servicesBox = pulse.querySelector("[data-np-pulse-services]");
        if (servicesBox) {
          var existingPills = servicesBox.querySelectorAll("[data-np-pulse-service]");
          if (existingPills.length) {
            existingPills.forEach(function (pill) {
              var id = String(pill.getAttribute("data-np-pulse-service") || "").toLowerCase().trim();
              var match = byID[id];
              if (!match) return;
              var existingText = String(pill.textContent || "");
              var colonIdx = existingText.indexOf(":");
              var pillLabel = colonIdx > 0 ? existingText.slice(0, colonIdx).trim() : match.label;
              pill.className = "np-pill " + match.pillClass;
              pill.textContent = pillLabel + ": " + match.state;
            });
          } else {
            servicesBox.replaceChildren();
            merged.slice(0, 8).forEach(function (entry) {
              var pill = document.createElement("span");
              pill.className = "np-pill " + entry.pillClass;
              pill.setAttribute("data-np-pulse-service", entry.id || "");
              pill.textContent = entry.label + ": " + entry.state;
              servicesBox.appendChild(pill);
            });
          }
        }
        if (pulse.dataset) pulse.dataset.npPulseLoaded = "true";
      })
      .catch(function () {});
  }

  kit.start(function (root) {
    mountEach("[data-np-cockpit-pulse]", root, loadCockpitPulse);
  });
})();
