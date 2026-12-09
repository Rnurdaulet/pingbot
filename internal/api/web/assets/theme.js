// Applied before first paint so a dark theme does not flash white.
(function () {
  try {
    var t = localStorage.getItem("pingbot-theme");
    if (t === "dark" || t === "light") document.documentElement.dataset.theme = t;
  } catch (e) {}
})();
