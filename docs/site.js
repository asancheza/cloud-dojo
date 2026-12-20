"use strict";

const status = document.getElementById("status");
const announce = message => { status.textContent = message; };
const themeButtons = [...document.querySelectorAll(".theme-toggle")];
function setTheme(theme) {
  document.documentElement.dataset.theme = theme;
  for (const button of themeButtons) {
    button.setAttribute("aria-label", `Switch to ${theme === "dark" ? "light" : "dark"} theme`);
    button.setAttribute("aria-pressed", String(theme === "light"));
  }
}
try {
  const saved = localStorage.getItem("cloud-local-lab-site-theme");
  if (saved === "dark" || saved === "light") setTheme(saved);
} catch (error) {
  announce(`Theme preference could not be loaded: ${error.message}`);
}
for (const button of themeButtons) {
  button.hidden = false;
  button.addEventListener("click", () => {
    const theme = document.documentElement.dataset.theme === "light" ? "dark" : "light";
    setTheme(theme);
    try {
      localStorage.setItem("cloud-local-lab-site-theme", theme);
    } catch (error) {
      announce(`Theme changed, but the preference could not be saved: ${error.message}`);
    }
  });
}
for (const button of document.querySelectorAll("[data-copy]")) {
  button.hidden = false;
  button.addEventListener("click", async () => {
    const code = document.getElementById(button.dataset.copy);
    try {
      await navigator.clipboard.writeText(code.textContent);
      announce("Command copied. Run it in your own terminal.");
    } catch (error) {
      announce(`Could not copy. Select the command and copy it manually: ${error.message}`);
    }
  });
}
