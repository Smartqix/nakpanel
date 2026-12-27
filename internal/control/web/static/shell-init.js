(function () {
  'use strict';
  try {
    var root = document.documentElement;
    if (root.classList) root.classList.add('nakpanel-js');
    if (window.navigator && /Mac|iPhone|iPad/.test(window.navigator.platform || '')) root.dataset.npMac = 'true';
    var theme = 'system';
    var collapsed = false;
    try {
      var storage = window.localStorage;
      if (storage) {
        theme = storage.getItem('np-theme') || 'system';
        collapsed = storage.getItem('np-sidebar-collapsed') === 'true';
      }
    } catch (_) {}
    var prefersDark = theme === 'system' && typeof window.matchMedia === 'function' && window.matchMedia('(prefers-color-scheme: dark)').matches;
    root.dataset.npTheme = (theme === 'dark' || prefersDark) ? 'dark' : 'light';
    var schemeMeta = document.querySelector && document.querySelector('meta[name="color-scheme"]');
    if (schemeMeta) {
      schemeMeta.content = (theme === 'dark' || theme === 'light') ? theme : 'light dark';
    }
    if (collapsed) {
      root.dataset.npSidebarCollapsed = 'true';
    }
  } catch (_) {}
})();
