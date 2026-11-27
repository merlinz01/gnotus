/*
 * Script for pages embedded in other sites with ?embed=1.
 * The page only shows its content, so links to other pages open
 * in the embedding page's window instead of the frame.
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
  link.target = '_top'
})
