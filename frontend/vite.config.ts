import {defineConfig, loadEnv} from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig(({mode}) => {
  const env = loadEnv(mode, '.', '');
  const runtimeEnv = (globalThis as unknown as {process?: {env?: Record<string, string | undefined>}}).process?.env;
  const backendUrl = env.VITE_WORKBENCH_BACKEND_URL ?? runtimeEnv?.VITE_WORKBENCH_BACKEND_URL ?? 'http://127.0.0.1:8080';
  return {
    plugins: [react()],
    // Embedded into polis.exe (internal/webui) so backend upgrades ship the UI.
    build: {outDir: '../internal/webui/dist', emptyOutDir: true},
    server: {
      port: 4173,
      proxy: {
        '/api': {
          target: backendUrl,
        },
      },
    },
  };
});
