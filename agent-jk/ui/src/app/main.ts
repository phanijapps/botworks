import { mount } from 'svelte';
import { initializeDesktopWindow } from '../shared/platform/desktop';
import App from './App.svelte';
import FloatingResultWindow from './FloatingResultWindow.svelte';
import { artifactReference } from '../shared/api/artifacts';
import { startConnectorDesktopSession } from '../shared/api/client';
import '../shared/styles/tokens.css';
import '../shared/styles/base.css';
import { applyColours, DEFAULT_THEME } from '../shared/styles/themes';

const initialScheme = 'light';
document.documentElement.dataset.scheme = initialScheme;
document.documentElement.dataset.theme = DEFAULT_THEME;
applyColours(document.documentElement, DEFAULT_THEME, initialScheme);

const params = new URLSearchParams(location.hash.slice(1));
const resultToken = params.get('botworks-result');
const artifactToken = params.get('botworks-artifact');
const graphToken = params.get('botworks-graph');
if (graphToken) {
  void import('../features/knowledge/graph/GraphWindow.svelte').then(({ default: GraphWindow }) => mount(GraphWindow, { target: document.getElementById('app')!, props: { token: graphToken } }));
} else if (resultToken) {
  mount(FloatingResultWindow, { target: document.getElementById('app')!, props: { token: resultToken } });
} else if (artifactToken || artifactReference(location.pathname)) {
  void import('./ArtifactWindow.svelte').then(({default: ArtifactWindow}) => mount(ArtifactWindow, {target:document.getElementById('app')!,props:{token:artifactToken||''}}));
} else {
  initializeDesktopWindow();
  startConnectorDesktopSession();
  mount(App, { target: document.getElementById('app')! });
}

// PWA: register the shell service worker in PRODUCTION builds only —
// dev keeps HMR clean (no cached shells fighting Vite).
if (import.meta.env.PROD && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    void navigator.serviceWorker.register("/sw.js").catch(() => {
      /* install is best-effort; the app works without it */
    });
  });
}
