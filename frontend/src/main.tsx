import React from 'react'
import ReactDOM from 'react-dom/client'
import './index.css'
import './lib/theme' // sets the saved theme before the first render
import App from './App'
import { ErrorBoundary } from './components/ErrorBoundary'

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ErrorBoundary>
      <App />
    </ErrorBoundary>
  </React.StrictMode>
)
