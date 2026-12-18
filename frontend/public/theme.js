// Applies the stored theme before the first paint, so a light page does not
// flash dark. It lives outside the bundle because it has to run before it.
const theme = localStorage.getItem("bf-theme");
if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
