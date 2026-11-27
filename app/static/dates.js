/** Show dates in the user's locale; data-localize="datetime" includes the time. */
export function localizeDates(root) {
  for (const time of root.querySelectorAll('time[data-localize]')) {
    const date = new Date(time.dateTime)
    if (isNaN(date)) continue
    time.textContent =
      time.dataset.localize === 'datetime'
        ? date.toLocaleString()
        : date.toLocaleDateString(undefined, { year: 'numeric', month: 'long', day: 'numeric' })
  }
}
