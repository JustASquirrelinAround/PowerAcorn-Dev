export function localDay(now = new Date()): string {
  return [now.getFullYear(), String(now.getMonth() + 1).padStart(2, '0'), String(now.getDate()).padStart(2, '0')].join('-')
}

// Service dates are calendar days. Keep the anniversary in February even
// when a battery fitted on leap day comes up for review in a shorter year.
export function reviewAnniversary(installed: string, years: number): string {
  if (!/^\d{4}-\d\d-\d\d$/.test(installed) || installed < '1970-01-01') return ''
  const date = new Date(installed)
  const year = date.getUTCFullYear() + years
  if (years < 1 || year > 9999 || !Number.isInteger(year) || date.toISOString().slice(0, 10) !== installed) return ''
  const month = date.getUTCMonth()
  date.setUTCFullYear(year)
  if (date.getUTCMonth() !== month) date.setUTCDate(0)
  return date.toISOString().slice(0, 10)
}
