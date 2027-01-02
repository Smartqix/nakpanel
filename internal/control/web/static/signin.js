// The only script sign-in, two-factor and error pages load besides the theme.
(function () {
  'use strict';

  function togglePassword(button) {
    var field = button.closest('.np-password-reveal').querySelector('input'), show = field.type === 'password';
    field.type = show ? 'text' : 'password';
    button.textContent = show ? 'Hide' : 'Show';
    button.setAttribute('aria-label', show ? 'Hide password' : 'Show password');
    field.focus();
  }

  document.querySelectorAll('[data-np-password-toggle]').forEach(function (button) {
    button.hidden = false;
    button.addEventListener('click', function () { togglePassword(button); });
  });

  document.querySelectorAll('form').forEach(function (form) {
    form.addEventListener('submit', function (event) {
      // A second press must not send a second attempt: failed attempts are counted.
      if (form.getAttribute('aria-busy') === 'true') { event.preventDefault(); return; }
      form.setAttribute('aria-busy', 'true');
      var button = form.querySelector('button[type="submit"]');
      if (button) setTimeout(function () { button.disabled = true; }, 0);
    });
  });
  // Coming back with the browser's Back button restores the page as it was left.
  window.addEventListener('pageshow', function (event) {
    if (!event.persisted) return;
    document.querySelectorAll('form[aria-busy]').forEach(function (form) {
      form.removeAttribute('aria-busy');
      form.querySelectorAll('button:disabled').forEach(function (button) { button.disabled = false; });
    });
  });

  document.querySelectorAll('[data-np-error-back]').forEach(function (button) {
    button.addEventListener('click', function () {
      if (window.history.length > 1) window.history.back(); else window.location.assign('/dashboard');
    });
  });
}());
