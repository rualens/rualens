import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// During development the API is proxied so the UI and API share an origin,
// exactly like behind the production reverse proxy.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: {
      '/api': process.env.RUALENS_API_URL ?? 'http://localhost:8000',
    },
  },
})
