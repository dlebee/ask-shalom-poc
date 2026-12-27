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

if (/Mac/.test(navigator.platform) || /Macintosh/.test(navigator.userAgent)) {
  document.documentElement.classList.add('mac')
}

render(<App />, document.getElementById('app')!)
