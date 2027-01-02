/* DNS records: filters, settings tabs and record forms. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit;
  var each = kit.each, lifetime = kit.lifetime, mountEach = kit.mountEach;

  function initializeDNSFilters(root) {
    mountEach("[data-np-dns-workspace]", root, function (workspace) {
      var search = workspace.querySelector("[data-np-dns-search]");
      var type = workspace.querySelector("[data-np-dns-type]");
      if (!search || !type) return;
      function filter() {
        var query = search.value.trim().toLowerCase();
        var selected = type.value.toUpperCase();
        var visible = 0;
        each("[data-np-dns-row]", workspace, function (row) {
          var matchesQuery = !query || (row.dataset.search || "").toLowerCase().indexOf(query) !== -1;
          var matchesType = !selected || (row.dataset.type || "").toUpperCase() === selected;
          row.hidden = !(matchesQuery && matchesType);
          if (!row.hidden) visible += 1;
        });
        each("[data-np-dns-group]", workspace, function (group) {
          group.hidden = !Array.prototype.some.call(group.querySelectorAll("[data-np-dns-row]"), function (row) { return !row.hidden; });
        });
        var count = workspace.querySelector("[data-np-dns-result-count]");
        var empty = workspace.querySelector("[data-np-dns-filter-empty]");
        if (count) count.textContent = visible + (visible === 1 ? " record" : " records");
        if (empty) empty.hidden = visible !== 0;
      }
      search.addEventListener("input", filter);
      type.addEventListener("change", filter);
      filter();
    });
  }

  function initializeDNSSettingsTabs(root) {
    mountEach("[data-np-dns-settings-workspace]", root, function (workspace) {
      var tabs = Array.prototype.slice.call(workspace.querySelectorAll("[data-np-dns-settings-tab]"));
      var panels = Array.prototype.slice.call(workspace.querySelectorAll("[data-np-dns-settings-panel]"));
      if (!tabs.length || !panels.length) return;

      function tabFromHash() {
        var hash = window.location.hash.replace(/^#/, "");
        if (!hash) return "";
        try {
          hash = decodeURIComponent(hash);
        } catch (_) {
          return "";
        }
        var target = document.getElementById(hash);
        if (!target || !workspace.contains(target)) return "";
        if (target.matches("details")) target.open = true;
        var panel = target.matches("[data-np-dns-settings-panel]") ? target : target.closest("[data-np-dns-settings-panel]");
        return panel ? panel.getAttribute("data-np-dns-settings-panel") : "";
      }

      function activate(name, moveFocus) {
        var active = tabs.some(function (tab) {
          return tab.getAttribute("data-np-dns-settings-tab") === name;
        }) ? name : (workspace.dataset.defaultTab || "records");
        tabs.forEach(function (tab) {
          var selected = tab.getAttribute("data-np-dns-settings-tab") === active;
          tab.setAttribute("aria-selected", selected ? "true" : "false");
          tab.setAttribute("tabindex", selected ? "0" : "-1");
          tab.classList.toggle("is-active", selected);
          if (selected) {
            if (moveFocus) tab.focus();
            // A deep link can open the last tab outside the mobile tab strip.
            var strip = tab.parentElement;
            if (strip.scrollWidth > strip.clientWidth) {
              var bounds = tab.getBoundingClientRect();
              var viewport = strip.getBoundingClientRect();
              if (bounds.right > viewport.right) strip.scrollLeft += bounds.right - viewport.right;
              if (bounds.left < viewport.left) strip.scrollLeft -= viewport.left - bounds.left;
            }
          }
        });
        panels.forEach(function (panel) {
          panel.hidden = panel.getAttribute("data-np-dns-settings-panel") !== active;
        });
      }

      tabs.forEach(function (tab, index) {
        tab.addEventListener("click", function (event) {
          event.preventDefault();
          var name = tab.getAttribute("data-np-dns-settings-tab");
          activate(name, false);
          window.history.replaceState(window.history.state, "", tab.getAttribute("href"));
        });
        tab.addEventListener("keydown", function (event) {
          if (event.key !== "ArrowRight" && event.key !== "ArrowLeft" && event.key !== "Home" && event.key !== "End") return;
          event.preventDefault();
          var next = index;
          if (event.key === "ArrowRight") next = (index + 1) % tabs.length;
          if (event.key === "ArrowLeft") next = (index + tabs.length - 1) % tabs.length;
          if (event.key === "Home") next = 0;
          if (event.key === "End") next = tabs.length - 1;
          var nextTab = tabs[next];
          activate(nextTab.getAttribute("data-np-dns-settings-tab"), true);
          window.history.replaceState(window.history.state, "", nextTab.getAttribute("href"));
        });
      });
      each("[data-np-dns-settings-jump]", workspace, function (link) {
        link.addEventListener("click", function (event) {
          event.preventDefault();
          activate(link.getAttribute("data-np-dns-settings-jump"), false);
          window.history.replaceState(window.history.state, "", link.getAttribute("href"));
          var menu = link.closest("details");
          if (menu) menu.open = false;
        });
      });
      activate(tabFromHash() || workspace.dataset.defaultTab || "records", false);
      window.addEventListener("hashchange", function () {
        var name = tabFromHash();
        if (name) activate(name, false);
      }, {signal:lifetime(workspace)});
    });
  }

  function initializeDNSRecordForms(root) {
    mountEach("[data-np-dns-record-form]", root, function (form) {
      var type = form.querySelector('select[name="record_type"]');
      if (!type) return;
      function updateFields() {
        var selected = type.value.toUpperCase();
        each("[data-np-dns-field]", form, function (field) {
          var kind = field.getAttribute("data-np-dns-field");
          var visible = kind === "priority" ? (selected === "MX" || selected === "SRV") : selected === "SRV";
          field.hidden = !visible;
          each("input, select, textarea", field, function (input) {
            input.disabled = !visible;
          });
        });
      }
      type.addEventListener("change", updateFields);
      updateFields();
    });
  }

  kit.onDialog("close", function (dialog) {
    var form = dialog.querySelector("[data-np-dns-record-form]");
    if (!form) return;
    form.reset();
    ui.forms.clearErrors(form);
    // Native reset does not fire change. Restore the original type's fields.
    form.elements.record_type.dispatchEvent(new Event("change"));
  });

  function closeMenus(except) {
    each(".np-dns-action-menu[open]", document, function (menu) { if (menu !== except) menu.open = false; });
  }

  document.addEventListener("click", function (event) {
    var summary = event.target.closest(".np-dns-action-menu > summary");
    closeMenus(summary && summary.parentElement);
    if (event.target.closest('a[href="#dns-zone-advanced"]')) {
      var advanced = document.getElementById("dns-zone-advanced");
      if (advanced) advanced.open = true;
    }
  });

  document.addEventListener("keydown", function (event) {
    if (event.key === "Escape" && !event.defaultPrevented) closeMenus(null);
  });

  kit.start(function (root) {
    initializeDNSFilters(root);
    initializeDNSSettingsTabs(root);
    initializeDNSRecordForms(root);
  });
})();
