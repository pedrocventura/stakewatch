import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api/aggregator': {
        target: 'http://localhost:8082',
        rewrite: (path: string) => path.replace(/^\/api\/aggregator/, ''),
        changeOrigin: true,
      },
      '/api/tracker': {
        target: 'http://localhost:8081',
        rewrite: (path: string) => path.replace(/^\/api\/tracker/, ''),
        changeOrigin: true,
      },
    },
  },
})
