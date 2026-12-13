// Apply the theme before first paint; lib/theme.ts takes over after load.
// A file of its own rather than an inline script, which the
// Content-Security-Policy of the UI does not allow.
try {
  var t = localStorage.getItem('rualens.theme')
  document.documentElement.dataset.theme =
    t === 'light' || t === 'dark' ? t : matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
} catch {}
