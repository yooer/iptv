import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { resolve } from 'node:path'

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@zq/sdk': resolve(import.meta.dirname, 'src/sdk/zq.js'),
    },
  },
  build: {
    outDir: resolve(import.meta.dirname, '../internal/webui/dist'),
    emptyOutDir: true,
  },
})
