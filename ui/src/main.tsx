import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { UserManager, WebStorageStateStore } from 'oidc-client-ts'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { AuthProvider } from 'react-oidc-context'
import { BrowserRouter } from 'react-router'

import App from './App'
import { ConfirmProvider } from './components/ConfirmDialog'
import { Toaster } from './components/ui/sonner'
import { ApiError, fetchConfig, setUserManager } from './lib/api'
import { errorMessage } from './lib/errors'
import { ConfigContext } from './lib/hooks'
import i18n, { initI18n } from './lib/i18n'
import { initTheme } from './lib/theme'
import '@fontsource-variable/geist'
import '@fontsource-variable/geist-mono'
import './index.css'

initTheme()

const root = createRoot(document.getElementById('root')!)

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      retry: (count, err) => !(err instanceof ApiError && err.status < 500) && count < 2,
    },
  },
})

async function start() {
  await initI18n()
  const config = await fetchConfig()
  if (!config.oidc.issuer || !config.oidc.client_id) {
    throw new Error(i18n.t('errors.authNotConfigured'))
  }
  const userManager = new UserManager({
    authority: config.oidc.issuer,
    client_id: config.oidc.client_id,
    redirect_uri: `${location.origin}/auth/callback`,
    post_logout_redirect_uri: `${location.origin}/`,
    scope: config.oidc.scopes,
    userStore: new WebStorageStateStore({ store: window.localStorage }),
    automaticSilentRenew: true,
  })
  setUserManager(userManager)

  root.render(
    <StrictMode>
      <ConfigContext value={config}>
        <AuthProvider
          userManager={userManager}
          onSigninCallback={() => {
            // Drop the authorization code from the URL; <Callback> navigates on.
            window.history.replaceState({}, document.title, '/auth/callback')
          }}
        >
          <QueryClientProvider client={queryClient}>
            <BrowserRouter>
              <ConfirmProvider>
                <App />
              </ConfirmProvider>
            </BrowserRouter>
            <Toaster />
          </QueryClientProvider>
        </AuthProvider>
      </ConfigContext>
    </StrictMode>,
  )
}

start().catch((err: unknown) => {
  root.render(
    <div style={{ maxWidth: 480, margin: '15vh auto', padding: 16, fontFamily: 'system-ui' }}>
      <h1 style={{ fontSize: 20 }}>{i18n.isInitialized ? i18n.t('errors.unavailable') : 'RuaLens is not available'}</h1>
      <p>{errorMessage(err)}</p>
    </div>,
  )
})
