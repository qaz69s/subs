// Applies the remembered theme before first paint (external file: CSP forbids inline scripts).
(function () {
  try {
    var t = localStorage.getItem('theme') || 'system'
    var dark = t === 'dark' || (t === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches)
    if (dark) document.documentElement.classList.add('dark')
    var p = localStorage.getItem('palette')
    if (p && p !== 'indigo') document.documentElement.setAttribute('data-palette', p)
  } catch (e) {}
})()
