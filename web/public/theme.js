// Applies the saved theme before first paint to avoid a flash, follows the system's when it changes, and
// gives the browser's own bars the page's ground. A file rather than an inline script, so the
// Content-Security-Policy can forbid inline scripts.
;(function () {
  var root = document.documentElement
  var bars = document.querySelector('meta[name="theme-color"]')
  var light = matchMedia('(prefers-color-scheme: light)')
  function apply() {
    var t = 'system'
    try {
      t = localStorage.getItem('servera.theme') || t
    } catch (e) {}
    root.dataset.theme = t === 'system' ? (light.matches ? 'light' : 'dark') : t
  }
  function paint() {
    bars.content = root.dataset.theme === 'light' ? '#ffffff' : '#000000'
  }
  apply()
  paint()
  light.addEventListener('change', apply)
  // Settings change it too.
  new MutationObserver(paint).observe(root, { attributes: true, attributeFilter: ['data-theme'] })
})()
