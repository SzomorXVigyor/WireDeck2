;(function () {
  try {
    var mode = localStorage.getItem('wd2_theme') || 'system'
    var isDark =
      mode === 'dark' ||
      (mode === 'system' && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches)
    var root = document.documentElement
    root.classList.toggle('dark', isDark)
    root.classList.toggle('light', !isDark)
    root.dataset.theme = isDark ? 'dark' : 'light'
    root.style.colorScheme = isDark ? 'dark' : 'light'
  } catch (e) {
    document.documentElement.classList.add('dark')
  }
})()
