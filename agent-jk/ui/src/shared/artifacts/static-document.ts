import createDOMPurify from 'dompurify';

// This is the same network-free, script-free document for the full viewer
// and a card thumbnail. Only inline raster image data is retained.
export function staticDocument(raw: string): string {
  const purifier = createDOMPurify(window);
  purifier.addHook('uponSanitizeAttribute', (node, attribute) => {
    if (attribute.attrName === 'src' && !(node.nodeName.toLowerCase() === 'img' &&
      /^data:image\/(?:png|jpeg|gif|webp);base64,/i.test(attribute.attrValue))) {
      attribute.keepAttr = false;
    }
  });
  const filtered = purifier.sanitize(raw, {
    WHOLE_DOCUMENT: true, RETURN_DOM: true,
    USE_PROFILES: {html: true, svg: true, svgFilters: true},
    FORBID_TAGS: ['script','iframe','object','embed','form','link','meta','base','audio','video','foreignObject'],
    FORBID_ATTR: ['href','xlink:href','srcset','action','formaction','target','ping'],
  });
  const policy = filtered.ownerDocument.createElement('meta');
  policy.httpEquiv = 'Content-Security-Policy';
  policy.content = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'";
  const head = filtered.querySelector('head');
  if (!head) throw new Error('Preview document unavailable.');
  head.prepend(policy);
  return '<!doctype html>' + filtered.outerHTML;
}
