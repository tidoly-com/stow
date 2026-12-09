// Light or dark: the system's, unless one chose otherwise on this device (the account menu). Loaded in the
// head, before the page is drawn, so that it never flashes the other way.
(function () {
  "use strict";
  const root = document.documentElement;
  const dark = window.matchMedia("(prefers-color-scheme: dark)");
  const chosen = () => {
    try { return localStorage.getItem("theme") || "system"; } catch (e) { return "system"; }
  };
  const apply = () => {
    const c = chosen();
    root.dataset.theme = c === "system" ? (dark.matches ? "dark" : "light") : c;
    document.querySelectorAll("[data-theme-set]").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.themeSet === c)));
    const lang = (document.cookie.match(/(?:^|; )stow_lang=([^;]*)/) || [])[1] || "auto"; // none: this device's
    document.querySelectorAll("[data-lang-set]").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.langSet === lang)));
  };
  apply();
  dark.addEventListener("change", apply);
  document.addEventListener("DOMContentLoaded", apply);
  document.addEventListener("click", (e) => {
    const l = e.target.closest("[data-lang-set]");
    if (l) { // the language is the server's to draw in, so it keeps the choice in a cookie and draws again
      const lang = l.dataset.langSet;
      document.cookie = lang === "auto" ? "stow_lang=; path=/; max-age=0" : "stow_lang=" + lang + "; path=/; max-age=31536000; samesite=lax";
      const again = () => {
        const u = new URL(location.href);
        u.searchParams.delete("lang"); // the address the app's window opened with would choose again
        location.replace(u);
      };
      if (window.stowLanguage) { // the app's window: the tray takes the same choice
        window.stowLanguage(lang).then(again, again);
      } else {
        again();
      }
      return;
    }
    const b = e.target.closest("[data-theme-set]");
    if (!b) return;
    try { localStorage.setItem("theme", b.dataset.themeSet); } catch (err) { /* this device will not remember */ }
    apply();
  });
})();
