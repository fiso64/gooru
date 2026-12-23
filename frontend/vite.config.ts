import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [sveltekit()],
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:5678'
    }
  },
  // Browser tests run against the preview. Without this it would share the proxy
  // above, and a request nobody mocked would reach whatever runs on that port.
  preview: { proxy: {} },
  test: {
    include: ['src/**/*.{test,spec}.{js,ts}']
  }
});
