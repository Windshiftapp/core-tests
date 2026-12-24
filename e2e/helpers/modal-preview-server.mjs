import { mkdtempSync, realpathSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { resolveCoreDir } from './core-path.mjs';

// Use production Vite/Svelte dependencies without a second install contract.
async function modalPreview() {
  const core = resolveCoreDir();
  const root = path.join(core, 'frontend');
  const dependencies = realpathSync(path.join(root, 'node_modules'));
  const { createServer } = await import(`${dependencies}/vite/dist/node/index.js`);
  const { svelte } = await import(`${dependencies}/@sveltejs/vite-plugin-svelte/src/index.js`);
  const { preprocessMeltUI } = await import(`${dependencies}/@melt-ui/pp/dist/index.js`);
  const { default: tailwind } = await import(`${dependencies}/@tailwindcss/vite/dist/index.mjs`);
  const fixtures = fileURLToPath(
    new URL(`../fixtures/${process.env.COMPONENT_FIXTURE || 'modal-flow'}`, import.meta.url)
  );
  const cacheDir = mkdtempSync(path.join(tmpdir(), 'modal-preview-'));
  const server = await createServer({
    configFile: false,
    root,
    cacheDir,
    resolve: { alias: { '@core': path.join(root, 'src') }, dedupe: ['svelte'] },
    plugins: [
      {
        name: 'component-preview-css-sources',
        enforce: 'pre',
        transform(source, id) {
          if (id === path.join(root, 'src/app.css')) return `${source}\n@source "${fixtures}";`;
        },
      },
      svelte({ configFile: false, preprocess: [preprocessMeltUI()] }),
      tailwind(),
      {
        name: 'modal-flow-preview',
        configureServer(server) {
          server.middlewares.use('/modal-flow', async (_req, res) => {
            const html = await server.transformIndexHtml(
              '/modal-flow',
              `<!doctype html><html><body><div id="app"></div>
            <script type="module">
              import { mount } from 'svelte';
              import Flow from '/@fs/${fixtures}/Flow.svelte';
               import '/src/app.css';
              mount(Flow, { target: document.getElementById('app') });
            </script></body></html>`
            );
            res.setHeader('Content-Type', 'text/html');
            res.end(html);
          });
        },
      },
    ],
    optimizeDeps: { entries: [], include: ['svelte', 'svelte/internal/client'] },
    server: { port: 0, host: '127.0.0.1', fs: { allow: [root, fixtures, dependencies] } },
  });
  await server.listen();
  return {
    url: `${server.resolvedUrls.local[0]}modal-flow`,
    close: async () => {
      await server.close();
      rmSync(cacheDir, { recursive: true, force: true });
    },
  };
}

const preview = await modalPreview();
process.stdout.write(`MODAL_PREVIEW_URL=${preview.url}\n`);
process.on('SIGTERM', async () => {
  await preview.close();
  process.exit(0);
});
