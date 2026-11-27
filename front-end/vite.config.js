import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const apiProxyTarget = process.env.API_PROXY_TARGET
const usePolling = process.env.DEV_WATCH_POLLING === '1'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: apiProxyTarget ? { '^/api(?:[/?]|$)': { target: apiProxyTarget, changeOrigin: false, ws: true } } : undefined,
    watch: usePolling ? { usePolling: true } : undefined,
  },
})
