import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// dev: `factory web` on :7070 serves the API; `npm run dev` proxies /api and /terminal to it.
export default defineConfig({
  plugins: [react()],
  // three.js and the factory meshes are big; the page comes from this Mac, so one file is fine
  build: { chunkSizeWarningLimit: 6000 },
  // changeOrigin off: the server's guard wants Host and Origin to match, or it refuses every action
  server: { proxy: { '/api': { target: 'http://127.0.0.1:7070', changeOrigin: false }, '/terminal': { target: 'http://127.0.0.1:7070', changeOrigin: false, ws: true } } },
})
