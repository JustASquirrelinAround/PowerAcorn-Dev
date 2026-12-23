export function csvURL(rows: string[][]): string {
  const csv = rows.map(row => row.map(value => {
    // Spreadsheet apps can evaluate formula prefixes even inside a quoted CSV cell.
    const safe = /^(?:\s*[=+@-]|[\t\r\n])/.test(value) ? "'" + value : value
    return '"' + safe.replaceAll('"', '""') + '"'
  }).join(',')).join('\r\n')
  return 'data:text/csv;charset=utf-8,' + encodeURIComponent(csv)
}
