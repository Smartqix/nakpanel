(function () {
  'use strict';
  try {
    var root = document.documentElement;
    if (root.classList) root.classList.add('nakpanel-js');
    var storage = window.localStorage;
    var theme = (storage && storage.getItem('np-theme')) || 'system';
    var prefersDark = theme === 'system' && typeof window.matchMedia === 'function' && window.matchMedia('(prefers-color-scheme: dark)').matches;
    root.dataset.npTheme = (theme === 'dark' || prefersDark) ? 'dark' : 'light';
    var schemeMeta = document.querySelector && document.querySelector('meta[name="color-scheme"]');
    if (schemeMeta) {
      schemeMeta.content = (theme === 'dark' || theme === 'light') ? theme : 'light dark';
    }
    if (storage && storage.getItem('np-sidebar-collapsed') === 'true') {
      root.dataset.npSidebarCollapsed = 'true';
    }
  } catch (_) {}
})();
