import { copyText } from '../clipboard';

// Post-DOMPurify Svelte action attaching quiet Copy buttons to fenced <pre>
// code blocks without relaxing DOMPurify's FORBID_TAGS: ['button'] guarantee.
export function codeCopy(node: HTMLElement) {
  function enhance() {
    for (const pre of node.querySelectorAll('pre')) {
      if (pre.querySelector('.code-copy-btn')) continue;
      pre.style.position = 'relative';
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'code-copy-btn';
      btn.textContent = 'Copy';
      btn.setAttribute('aria-label', 'Copy code');
      btn.addEventListener('click', () => {
        const text = pre.querySelector('code')?.textContent ?? pre.textContent ?? '';
        void copyText(text).then((copied) => {
          if (!copied) return;
          btn.textContent = 'Copied';
          setTimeout(() => { btn.textContent = 'Copy'; }, 1400);
        });
      });
      pre.appendChild(btn);
    }
  }
  enhance();
  const observer = new MutationObserver(enhance);
  observer.observe(node, { childList: true, subtree: true });
  return {
    destroy() { observer.disconnect(); },
  };
}
