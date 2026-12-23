// Run before the first paint, including on server-rendered sign-in pages.
try {
  const choice = localStorage.getItem('poweracorn.theme')
  if (choice === 'light' || choice === 'dark') document.documentElement.dataset.theme = choice
} catch {
  // Storage may be disabled. The page follows the system by default.
}
