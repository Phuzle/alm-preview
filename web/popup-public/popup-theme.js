// The extension popup's theme before the first paint: the choice it last
// read from the API's settings (kept in its own localStorage), else the system's.
;(function () {
  var t = "system"
  try {
    t = localStorage.getItem("theme") || "system"
  } catch (e) {
    // storage blocked: follow the system
  }
  var d = t === "dark" || (t !== "light" && window.matchMedia("(prefers-color-scheme: dark)").matches)
  var e = document.documentElement
  e.classList.toggle("dark", d)
  e.dataset.theme = t
  e.style.colorScheme = d ? "dark" : "light"
})()
