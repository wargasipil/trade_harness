import react from '@vitejs/plugin-react';
import { colorModeScript } from '@wargasipil/san-ui-kit/theme';
import { defineConfig } from 'vite';

// The build goes to web/dist, which the Go binary embeds when it is built
// with -tags webdist (build.sh / build.ps1 add the tag when dist/index.html
// exists). `npm run dev` serves the app with hot reload on 127.0.0.1:5196
// and passes the Connect API (/trade_harness.v1.*) on to a running
// `trade_harness serve` (THS_API, default http://127.0.0.1:7496).
const api = process.env.THS_API ?? 'http://127.0.0.1:7496';

export default defineConfig({
  plugins: [
    react(),
    // The colour mode is set before the first paint, so a dark page does not
    // flash white.
    {
      name: 'color-mode',
      transformIndexHtml: () => [{ tag: 'script', children: colorModeScript(), injectTo: 'head-prepend' }],
    },
  ],
  base: '/',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 2000,
  },
  server: {
    host: '127.0.0.1',
    port: 5196,
    strictPort: true,
    // changeOrigin makes the Host header 127.0.0.1:<port>, which the
    // server's DNS-rebinding check accepts.
    proxy: { '/trade_harness.v1.': { target: api, changeOrigin: true } },
  },
});
