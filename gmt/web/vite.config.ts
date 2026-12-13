import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig(({ mode }) => ({
  plugins: [react()],
  server: {
    port: 5175,
    proxy: {
      '/api': {
        target: loadEnv(mode, process.cwd()).VITE_GMT_API || 'http://127.0.0.1:7100',
        changeOrigin: true,
      },
    },
  },
}))
