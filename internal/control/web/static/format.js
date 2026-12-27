/* The panel's one format for dates and sizes, the same as the Go package
   internal/control/display. */
(function () {
  "use strict";
  var months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

  function parse(value) {
    var date = value ? new Date(value) : null;
    // The server sends year 1 for a time it does not have.
    return date && Number.isFinite(date.getTime()) && date.getUTCFullYear() > 1 ? date : null;
  }

  function two(value) { return String(value).padStart(2, "0"); }

  function day(value) {
    var date = parse(value);
    return date ? date.getUTCDate() + " " + months[date.getUTCMonth()] + " " + date.getUTCFullYear() : "Unknown";
  }

  function time(value) {
    var date = parse(value);
    return date ? day(date) + ", " + two(date.getUTCHours()) + ":" + two(date.getUTCMinutes()) + " UTC" : "Unknown";
  }

  function count(value, noun) { return value + " " + noun + (value === 1 ? "" : "s"); }

  function ago(value, now) {
    var date = parse(value);
    if (!date) return "Unknown time";
    var age = Number(now === undefined ? Date.now() : now) - date.getTime();
    var ahead = age <= -60000, distance = Math.abs(age), text;
    if (distance < 60000) return "just now";
    if (distance < 3600000) text = count(Math.floor(distance / 60000), "minute");
    else if (distance < 86400000) text = count(Math.floor(distance / 3600000), "hour");
    else if (ahead) text = count(Math.floor(distance / 86400000), "day");
    else if (distance < 2 * 86400000) return "yesterday";
    else if (distance < 30 * 86400000) text = count(Math.floor(distance / 86400000), "day");
    else return day(date);
    return ahead ? "in " + text : text + " ago";
  }

  // One KB is 1,024 bytes.
  function size(bytes) {
    var value = Math.max(0, Number(bytes) || 0), units = ["KB", "MB", "GB", "TB"], unit = 0;
    if (value < 1024) return value + " B";
    function rounded(amount) { return amount < 99.95 ? Math.round(amount * 10) / 10 : Math.round(amount); }
    for (value /= 1024; unit < units.length - 1 && rounded(value) >= 1024; unit++) value /= 1024;
    return rounded(value) + " " + units[unit];
  }

  // A size kept in megabytes. A negative one has no limit.
  function megabytes(value) {
    if (value < 0) return "unlimited";
    return Number(value) ? size(value * 1048576) : "0 MB";
  }

  // A stored state, such as "waiting_retry", as people read it.
  function state(value) {
    var words = String(value || "unknown").replace(/[_-]+/g, " ");
    return words.charAt(0).toUpperCase() + words.slice(1).toLowerCase();
  }

  var api = {state: state, day: day, time: time, ago: ago, size: size, megabytes: megabytes};
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  if (typeof window !== "undefined") {
    window.NakpanelUI = window.NakpanelUI || {};
    window.NakpanelUI.format = api;
  }
})();
