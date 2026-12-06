// pattern: Imperative Shell

import {StrictMode} from 'react';
import {createRoot} from 'react-dom/client';
import {App} from './app/App';
import {getDesktopRuntime, isDesktopHost} from './lib/desktop-bridge';
import './styles/tokens.css';
import './styles/globals.css';

const root = document.getElementById('root');
if (root === null) {
  throw new Error('failed to mount Polis workbench: root element is missing');
}

const render = () => {
  const app = createRoot(root);
  app.render(<StrictMode><App /></StrictMode>);
  return app;
};
let app = render();

// The packaged entry point owns version checks, including rollback to packaged assets.
if (isDesktopHost() && !document.documentElement.dataset.groupPages) {
  async function checkPages() {
    try {
      if (document.activeElement?.matches('input, textarea, select, [contenteditable]')) return;
      const {api_base_url, session_token} = await getDesktopRuntime();
      if (!api_base_url || !session_token) return;
      const active = document.documentElement.dataset.groupPages;
      const response = await fetch(`${api_base_url}/api/desktop/pages?hash=${active ?? ''}`, {
        headers: {'X-Polis-Desktop-Token': session_token}, cache:'no-store', redirect:'error',
      });
      if (response.status === 204 && active) location.reload();
      if (response.status !== 200) return;
      const bytes = await response.arrayBuffer();
      const hash = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)), b => b.toString(16).padStart(2, '0')).join('');
      if (response.headers.get('X-Polis-Pages') !== hash) throw new Error('Page bundle digest mismatch');
      if (active === hash) return;
      if (active) { location.reload(); return; }
      const bundle = JSON.parse(new TextDecoder().decode(bytes)) as {css:string; js:string};
      const style = document.createElement('style');
      style.textContent = bundle.css;
      const url = URL.createObjectURL(new Blob([bundle.js], {type:'text/javascript'}));
      app.unmount();
      document.head.append(style);
      document.documentElement.dataset.groupPages = hash;
      try {
        await import(/* @vite-ignore */ url);
      } catch (error) {
        delete document.documentElement.dataset.groupPages;
        style.remove();
        app = render();
        throw error;
      } finally { URL.revokeObjectURL(url); }
    } catch (error) {
      console.warn('Polis page update deferred', error);
    } finally { setTimeout(checkPages, 15000); }
  }
  void checkPages();
}
