import { render } from 'preact'
import '@fontsource/rubik/300.css'
import '@fontsource/rubik/400.css'
import '@fontsource/rubik/500.css'
import '@fontsource/rubik/600.css'
import '@fontsource/heebo/300.css'
import '@fontsource/heebo/400.css'
import '@fontsource/heebo/500.css'
import '@fontsource/heebo/700.css'
import '@fontsource/jetbrains-mono/400.css'
import '@fontsource/jetbrains-mono/600.css'
import './styles.css'
import { App } from './app.tsx'
import { watchErrors } from './broken'

if (/Mac/.test(navigator.platform) || /Macintosh/.test(navigator.userAgent)) {
  document.documentElement.classList.add('mac')
}

// A file that is dropped beside the places for it would open in place of the app.
for (const what of ['dragover', 'drop'] as const) addEventListener(what, (e) => { if (e.dataTransfer?.types.includes('Files')) e.preventDefault() })

watchErrors()
render(<App />, document.getElementById('app')!)
