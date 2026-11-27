// Apply the color mode before the page is shown, so it doesn't flash.
// Loaded synchronously from <head>, and kept separate from app.js since that runs later.
// Embedded pages set data-color-mode instead of using the saved mode,
// where "auto" follows the system setting.
{
  const root = document.documentElement
  const systemDark = window.matchMedia('(prefers-color-scheme: dark)')
  const applyColorMode = () => {
    const mode = root.dataset.colorMode || localStorage.getItem('color-mode') || 'light'
    const theme = mode === 'auto' ? (systemDark.matches ? 'dark' : 'light') : mode
    root.setAttribute('data-theme', theme)
  }
  applyColorMode()
  if (root.dataset.colorMode) {
    systemDark.addEventListener('change', applyColorMode)
    // Lets embed.js change the mode
    window.applyColorMode = applyColorMode
  }
}
