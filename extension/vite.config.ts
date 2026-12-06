import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { resolve } from 'path'

export default defineConfig({
  plugins: [vue()],
  build: {
    lib: {
      entry: resolve(__dirname, 'src/index.ts'),
      formats: ['es'],
      fileName: () => 'index.js'
    },
    rollupOptions: {
      external: [
        'vue',
        'vue-router',
        'pinia',
        'vue3-gettext',
        '@opencloud-eu/web-pkg',
        '@opencloud-eu/design-system',
        '@opencloud-eu/web-client'
      ]
    },
    outDir: 'dist',
    emptyOutDir: true
  }
})
