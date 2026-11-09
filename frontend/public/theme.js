// Puts the Settings page's theme on the page before anything is painted, so a
// reload doesn't flash the other one. It's a script of its own and not part of the
// bundle, which runs too late, and the CSP allows no inline ones. Its rules are
// readTheme's in src/theme.ts; theme.test.ts checks they agree.
(function () {
  try {
    var theme = localStorage.getItem("sprintdown.theme");
    if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
  } catch (e) {
    // Storage is off, so the page follows the system.
  }
})();
