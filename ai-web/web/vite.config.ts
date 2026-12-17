import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'

// The portal only talks to its BFF. In development Vite forwards /api and
// /auth (sign-in) to the BFF (default http://localhost:8080, override with
// BFF_URL).
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    proxy: {
      '/api': { target: process.env.BFF_URL ?? 'http://localhost:8080', changeOrigin: true },
      '/auth': { target: process.env.BFF_URL ?? 'http://localhost:8080', changeOrigin: true },
    },
  },
})
