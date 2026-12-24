import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// dev: `factory web` on :7070 serves the API; `npm run dev` proxies /api to it.
export default defineConfig({
  plugins: [react()],
  // three.js is big; the page comes from this Mac, so one file is fine
  build: { chunkSizeWarningLimit: 1000 },
  // changeOrigin off: the server's guard wants Host and Origin to match, or it refuses every action
  server: { proxy: { '/api': { target: 'http://127.0.0.1:7070', changeOrigin: false } } },
})
