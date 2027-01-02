/* Hosting settings and logs of one website. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var lifetime = kit.lifetime, mountEach = kit.mountEach,
    setFormDirtyState = kit.setFormDirtyState, showRefusal = kit.showRefusal;

  function buildSitePolicyPatch(form) {
    function number(name) {
      var input = form.elements[name];
      var value = input ? parseInt(input.value, 10) : 0;
      return isNaN(value) ? 0 : value;
    }
    function checked(name) {
      var input = form.querySelector('input[type="checkbox"][name="' + name + '"]');
      return !!(input && input.checked);
    }
    function value(name) {
      var input = form.elements[name];
      return input ? input.value.trim() : "";
    }
    function csv(name) {
      return value(name).split(",").map(function (item) { return item.trim(); }).filter(Boolean);
    }
    var patch = {};
    if (form.elements.site_cgi) patch.permissions = {cgi: checked("site_cgi")};
    if (form.elements.site_request_rate || form.elements.site_preferred_domain) {
      patch.web = {
        preferred_domain: value("site_preferred_domain"), index_files: value("site_index_files"),
        request_body_limit_mb: number("site_body_limit"), compression: checked("site_compression"),
        cache_ttl_seconds: number("site_cache_ttl"), request_rate_per_second: number("site_request_rate"),
        request_burst: number("site_request_burst"), max_connections: number("site_max_connections"),
        connect_timeout_seconds: number("site_connect_timeout"), read_timeout_seconds: number("site_read_timeout"),
        security_header_preset: value("site_security_headers"), request_filter: value("site_request_filter"), allowed_cidrs: csv("site_allowed_cidrs"),
        error_document_404: value("site_error_document_404"), error_document_50x: value("site_error_document_50x"),
        static_cache: checked("site_static_cache"),
        fastcgi_microcache: checked("site_fastcgi_microcache")
      };
    }
    if (form.elements.site_fpm_children || form.elements.site_php_memory) {
      patch.php = {
        fpm_mode: value("site_fpm_mode"), fpm_max_children: number("site_fpm_children"),
        fpm_max_requests: number("site_fpm_requests"), fpm_idle_timeout_seconds: number("site_fpm_idle"),
        request_terminate_timeout_seconds: number("site_fpm_terminate"), memory_limit_mb: number("site_php_memory"),
        max_execution_seconds: number("site_php_execution"), max_input_seconds: number("site_php_input"),
        post_max_mb: number("site_php_post"), upload_max_mb: number("site_php_upload"),
        log_errors: checked("site_php_log_errors"), display_errors: checked("site_php_display_errors"),
        allow_url_fopen: checked("site_php_url_fopen"), opcache_enabled: checked("site_php_opcache"),
        opcache_memory_mb: number("site_php_opcache_memory"),
        exec_enabled: checked("site_php_exec")
      };
    }
    form.querySelector("[data-np-policy-patch]").value = JSON.stringify(patch);
  }

  function submitSitePolicyForm(form, submitter) {
    var pageSignal = lifetime(form);
    if (form.getAttribute("aria-busy") === "true") return;
    ui.forms.clearErrors(form);
    var body = new URLSearchParams(new window.FormData(form));
    var advanced = form.querySelector(".np-php-advanced");
    if (advanced) {
      // Hidden checkbox fallbacks share the visible control's name. Remove
      // both values together so unchanged options keep inheriting the plan.
      advanced.querySelectorAll('input[name]:not([type="hidden"]), select[name]').forEach(function (field) {
        var changed = field.type === "checkbox" ? field.checked !== field.defaultChecked :
          field.tagName === "SELECT" ? !field.selectedOptions[0].defaultSelected : field.value !== field.defaultValue;
        if (!changed) body.delete(field.name);
      });
    }
    if (submitter && submitter.name) body.append(submitter.name, submitter.value);
    var action = submitter && submitter.hasAttribute("formaction") ? submitter.formAction : form.action;
    var submitLabel = submitter && submitter.textContent;
    if (submitter) submitter.textContent = submitter.name === "reset_scope" ? "Resetting…" : "Saving…";
    window.NakpanelUI.setBusy(form, true);
    form.inert = true;
    return fetch(action, {method: "POST", body: body, signal: pageSignal}).then(function (response) {
      return response.json();
    }).then(function (result) {
      if (form.isConnected === false || pageSignal.aborted) return;
      if (!result || result.ok !== true || !result.location) throw new Error("Check the settings status before submitting again.");
      setFormDirtyState(form, false);
      if (window.NakpanelUI.navigate) return window.NakpanelUI.navigate(result.location, {replace: true, refresh: true});
      window.location.assign(result.location);
    }).catch(function (error) {
      if (form.isConnected === false || pageSignal.aborted) return;
      form.inert = false;
      showRefusal(form, error);
    }).finally(function () {
      form.inert = false;
      if (submitter) submitter.textContent = submitLabel;
      window.NakpanelUI.setBusy(form, false);
      var dirtySubmits = form.querySelectorAll ? form.querySelectorAll("[data-np-dirty-submit]") : (form.querySelector && form.querySelector("[data-np-dirty-submit]") ? [form.querySelector("[data-np-dirty-submit]")] : []);
      Array.prototype.forEach.call(dirtySubmits, function (dirtySubmit) {
        if (dirtySubmit) dirtySubmit.disabled = form.dataset.npDirty !== "true";
      });
    });
  }

  function syncTaskTarget(form) {
    form.querySelectorAll("[data-np-task-target]").forEach(function (field) {
      var active = field.dataset.npTaskTarget === form.elements.kind.value;
      field.closest("label").hidden = !active;
      field.disabled = !active;
      field.required = active;
    });
  }

  function initSiteLogs(root) {
    mountEach("[data-np-site-task]", root, function (task) {
      function sync() { syncTaskTarget(task); }
      task.elements.kind.addEventListener("change", sync);
      task.addEventListener("reset", function () { queueMicrotask(sync); });
      sync();
    });
    var allowedSiteLogSources = ["nginx_access", "nginx_error", "php_fpm", "php_deployment", "php_worker", "task"];
    mountEach("[data-np-site-logs]", root, function (workspace) {
      var form = workspace.querySelector("[data-np-site-log-filter]");
      var sourceSelect = form && form.elements.source;
      var requestedLogSource = new URLSearchParams(window.location.search).get("source");
      if (sourceSelect && allowedSiteLogSources.indexOf(requestedLogSource) !== -1) sourceSelect.value = requestedLogSource;
      var output = workspace.querySelector("[data-np-site-log-output]");
      var more = workspace.querySelector("[data-np-site-log-more]");
      var download = workspace.querySelector("[data-np-site-log-download]");
      var help = workspace.querySelector("[data-np-log-help]");
      var guidance = workspace.querySelector("[data-np-log-guidance]");
      var explanationScope;
      lifetime(workspace).addEventListener("abort", function () {
        if (explanationScope) explanationScope.abort();
      }, {once: true});
      var requestNumber = 0;
      var cursor = 0, applied;
      function load(reset) {
        var params = new URLSearchParams(new FormData(form));
        // A cursor belongs to one query. Never skip the first page of a new source.
        if (reset || applied !== params.toString()) cursor = 0;
        applied = params.toString();
        params.set("cursor", String(cursor));
        params.set("limit", "250");
        params.set("bytes", String(512 * 1024));
        var ticket = ++requestNumber;
        more.hidden = true;
        download.hidden = true;
        if (explanationScope) explanationScope.abort();
        if (help) { help.hidden = true; help.open = false; guidance.replaceChildren(); }
        output.textContent = "Loading…";
        fetch("/sites/" + workspace.dataset.siteId + "/logs/data?" + params.toString(), {headers: {"Accept": "application/json"}, signal: lifetime(workspace)})
          .then(function (response) { if (!response.ok) throw new Error("Log source is unavailable"); return response.json(); })
          .then(function (result) {
            if (ticket !== requestNumber || !workspace.isConnected) return;
            if (help && window.NakpanelExplainLog) {
              var findings = window.NakpanelExplainLog(result.lines || [], params.get("source"));
              findings.forEach(function (finding) {
                var title = document.createElement("strong");
                var text = document.createElement("p");
                title.textContent = finding.title + " · " + (finding.lines.length === 1 ? "Line " : "Lines ") + finding.lines.slice(0, 6).join(", ") + (finding.lines.length > 6 ? "…" : "");
                text.textContent = finding.detail;
                guidance.append(title, text);
              });
              help.hidden = !findings.length;
              if (findings.length && window.NakpanelLocalHelp) {
                explanationScope = new AbortController();
                window.NakpanelLocalHelp(guidance, findings.map(function (finding) { return finding.title; }), explanationScope.signal);
              }
            }
            download.hidden = !(result.lines || []).length;
            output.textContent = (result.lines || []).join("\n") || "No matching log entries.";
            output.scrollTop = 0;
            cursor = result.next_cursor || 0;
            more.hidden = !result.truncated;
            if (result.rotated) params.set("cursor", "0");
            download.href = "/sites/" + workspace.dataset.siteId + "/logs/data?" + params.toString() + "&download=1";
          })
          .catch(function (error) { if (ticket === requestNumber && workspace.isConnected) { output.textContent = error.message; more.hidden = true; } });
      }
      form.addEventListener("submit", function (event) { event.preventDefault(); load(true); });
      form.elements.source.addEventListener("change", function () { load(true); });
      more.addEventListener("click", function () { load(false); });
      load(true);
    });
  }

  document.addEventListener("submit", function (event) {
    var form = event.target.closest("[data-np-site-policy-builder], [data-np-site-policy-form]");
    if (!form) return;
    if (form.matches("[data-np-site-policy-builder]")) buildSitePolicyPatch(form);
    event.preventDefault();
    submitSitePolicyForm(form, event.submitter);
  });

  kit.start(initSiteLogs);
})();
