/*
 * Script for pages embedded in other sites with ?embed=1.
 * The page only shows its content, so links to other pages open in a new tab,
 * leaving the embedding page as it is.
 *
 * The embedding page can change the color mode with
 * frame.contentWindow.postMessage({ gnotusTheme: 'dark' }, '*'),
 * using "light", "dark" or "auto" to follow the system setting.
 */

import { localizeDates } from './dates.js'

localizeDates(document)

document.addEventListener('click', (event) => {
  const link = event.target.closest('a[href]')
  if (!link || link.target) return
  const url = new URL(link.href)
  // Let in-page anchors scroll the frame
  const samePage =
    url.origin === location.origin &&
    url.pathname + url.search === location.pathname + location.search
  if (url.hash && samePage) return
  link.target = '_blank'
  link.relList.add('noopener')
})

const COLOR_MODES = ['light', 'dark', 'auto']

window.addEventListener('message', (event) => {
  if (event.source !== window.parent) return
  const mode = event.data?.gnotusTheme
  if (!COLOR_MODES.includes(mode)) return
  document.documentElement.dataset.colorMode = mode
  window.applyColorMode()
})
