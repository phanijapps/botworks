// A named native command channel is installed only by the desktop window.
// The session capability is scoped to that window's lifetime and origin.
export type WorkspaceMode = 'workbench' | 'focus' | 'pocket' | 'monitor';
type NativeAction = WorkspaceMode | 'pin' | 'unpin' | 'minimize' | 'maximize' | 'close';
type NativeBridge = { webkit?: { messageHandlers?: { external?: { postMessage: (value: string) => void } } }; chrome?: { webview?: { postMessage: (value: string) => void } } };
const key = 'botworks-window-session';
let capability = '';
export function initializeDesktopWindow() {
  const hash = new URLSearchParams(location.hash.slice(1));
  const token = hash.get('botworks-window');
  const bridge = window as unknown as NativeBridge;
  if (!bridge.webkit?.messageHandlers?.external && !bridge.chrome?.webview) return;
  try {
    if (token) { if (sessionStorage.getItem(key)!==token) sessionStorage.removeItem(key+'-mode'); sessionStorage.setItem(key, token); }
    capability = token || sessionStorage.getItem(key) || '';
  } catch { capability = token || ''; }
  if (capability) { post('wails:runtime:ready'); ensureResultChannel(); ensureArtifactChannel(); }
  if (token) {
    hash.delete('botworks-window');
    history.replaceState(history.state, '', location.pathname + location.search + (hash.size ? '#'+hash.toString() : ''));
  }
}
export function isDesktopWindow() { return !!capability; }
function post(value: string) {
  if (!capability) return false;
  const bridge = window as unknown as NativeBridge;
  if (bridge.webkit?.messageHandlers?.external) { bridge.webkit.messageHandlers.external.postMessage(value); return true; }
  if (bridge.chrome?.webview) { bridge.chrome.webview.postMessage(value); return true; }
  return false;
}
export function desktopWorkspaceMode(): WorkspaceMode {
  if (!capability) return 'workbench';
  try {
    const mode = sessionStorage.getItem(key+'-mode');
    if (mode === 'focus' || mode === 'pocket' || mode === 'monitor') return mode;
  } catch { /* storage unavailable */ }
  return 'workbench';
}
export function nativeWindowAction(action: NativeAction) {
  const sent = post('wails:event:emit:botworks:'+capability+':'+action);
  if (sent && ['workbench','focus','pocket','monitor'].includes(action)) {
    try { sessionStorage.setItem(key+'-mode',action); } catch { /* storage unavailable */ }
  }
  return sent;
}
export function nativeDrag(event: PointerEvent) { if (event.button === 0) post('wails:drag'); }
export function nativeResize(edge: string, event: PointerEvent) { if (event.button === 0) { event.preventDefault(); post('wails:resize:'+edge+'-resize'); } }

export type FloatingResultReference = { sessionId: string; messageId: string; ward?: string | null };
let resultChannel: BroadcastChannel | undefined;
let pendingResult: FloatingResultReference | undefined;
function ensureResultChannel() {
  if (!capability || typeof BroadcastChannel === 'undefined' || resultChannel) return;
  resultChannel = new BroadcastChannel('botworks-result:'+capability);
  resultChannel.onmessage = event => {
    if (event.data === 'ready' && pendingResult) resultChannel?.postMessage(pendingResult);
    const reference = event.data?.return;
    if (reference && typeof reference.sessionId === 'string' && typeof reference.messageId === 'string') {
      window.dispatchEvent(new CustomEvent('botworks:return-result', { detail: reference }));
    }
  };
}
export function acknowledgeNativeResultReturn(reference: FloatingResultReference) {
  resultChannel?.postMessage({ returned: reference });
}
export function floatNativeResult(reference: FloatingResultReference): boolean {
  ensureResultChannel();
  if (!resultChannel) return false;
  pendingResult = reference;
  resultChannel.postMessage(reference);
  return post('wails:event:emit:botworks:'+capability+':float');
}
export function closeNativeResult(token: string, returnToChat = false) {
  const bridge = window as unknown as NativeBridge;
  const message = 'wails:event:emit:botworks:'+token+(returnToChat?':return-result':':close-result');
  if (bridge.webkit?.messageHandlers?.external) bridge.webkit.messageHandlers.external.postMessage(message);
  else bridge.chrome?.webview?.postMessage(message);
}

// The knowledge graph window (knowledge-graph D): a view-only pop-out the
// desktop opens beside Pin / Contract window. The webview emits a Wails
// event; the Go side owns the window and its lifetime (artifact_window.go's
// sibling, graph_window.go). A second click focuses the open one.
export function openNativeGraph(): boolean {
  return post('wails:event:emit:botworks:' + capability + ':graph');
}
export function closeNativeGraph(token: string) {
  const bridge = window as unknown as NativeBridge;
  const message = 'wails:event:emit:botworks:' + token + ':close-graph';
  if (bridge.webkit?.messageHandlers?.external) bridge.webkit.messageHandlers.external.postMessage(message);
  else bridge.chrome?.webview?.postMessage(message);
}

export type ArtifactReference = { id: string; revision: string };
export type ArtifactReturn = ArtifactReference & { sessionId: string };
let artifactChannel: BroadcastChannel | undefined;
let pendingArtifact: ArtifactReference | undefined;
function ensureArtifactChannel() {
  if (!capability || typeof BroadcastChannel === 'undefined' || artifactChannel) return;
  artifactChannel = new BroadcastChannel('botworks-artifact:'+capability);
  artifactChannel.onmessage = event => {
    if (event.data === 'ready' && pendingArtifact) artifactChannel?.postMessage(pendingArtifact);
    const reference = event.data?.returnArtifact;
    if (reference && reference.id === pendingArtifact?.id && reference.revision === pendingArtifact?.revision && typeof reference.sessionId === 'string') {
      window.dispatchEvent(new CustomEvent('botworks:return-artifact', { detail: reference }));
    }
  };
}
export function openNativeArtifact(reference: ArtifactReference): boolean {
  ensureArtifactChannel();
  if (!artifactChannel) return false;
  pendingArtifact = reference;
  artifactChannel.postMessage(reference);
  return post('wails:event:emit:botworks:'+capability+':artifact');
}
export function acknowledgeNativeArtifactReturn(reference: ArtifactReturn) {
  artifactChannel?.postMessage({ returnedArtifact: reference });
}
export function closeNativeArtifact(token: string, returnToChat = false) {
  const bridge = window as unknown as NativeBridge;
  const message = 'wails:event:emit:botworks:'+token+(returnToChat?':return-artifact':':close-artifact');
  if (bridge.webkit?.messageHandlers?.external) bridge.webkit.messageHandlers.external.postMessage(message);
  else bridge.chrome?.webview?.postMessage(message);
}

export function dragNativeArtifact(event: PointerEvent) {
  if (event.button !== 0) return;
  const bridge = window as unknown as NativeBridge;
  if (bridge.webkit?.messageHandlers?.external) bridge.webkit.messageHandlers.external.postMessage('wails:drag');
  else bridge.chrome?.webview?.postMessage('wails:drag');
}
