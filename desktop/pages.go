package main

import (
	"fmt"
	"html"
	"strings"
	"time"
)

// The shell's whole UI: two inline pages, shown before the product is ready
// and when it fails. Everything else the window shows is the product's.
// No assets, no build step, no theme of its own — `color-scheme` follows
// the desktop.

const pageStyle = `
:root { color-scheme: light dark; }
body { margin: 0; min-height: 100vh; display: grid; place-items: center;
  font: 15px/1.5 system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  background: Canvas; color: CanvasText; }
main { max-width: 46rem; padding: 2rem; }
h1 { font-size: 1.15rem; font-weight: 600; margin: 0 0 .5rem; }
p { margin: 0 0 .75rem; }
code, pre { font: 13px/1.45 ui-monospace, "SF Mono", Menlo, Consolas, monospace; }
pre { white-space: pre-wrap; word-break: break-word; padding: .75rem 1rem; border-radius: 6px;
  background: color-mix(in srgb, CanvasText 7%, Canvas); max-height: 40vh; overflow: auto; }
.muted { opacity: .7; }
.spin { display: inline-block; width: .8em; height: .8em; margin-right: .6em; border-radius: 50%;
  border: 2px solid currentColor; border-right-color: transparent; animation: spin .9s linear infinite;
  vertical-align: -0.1em; }
@keyframes spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
`

func startingPage(home, addr string, timeout time.Duration) string {
	return page("Starting "+productName, fmt.Sprintf(`
<h1><span class="spin" aria-hidden="true"></span>Starting %s</h1>
<p>The product is starting under <code>%s</code> and will answer on <code>%s</code>.</p>
<p class="muted">A first start bootstraps the home and can take a minute. This window gives up after %s and says why.</p>`,
		html.EscapeString(productName), html.EscapeString(home), html.EscapeString(addr), timeout))
}

func failedPage(err error, bin string) string {
	return page(productName+" did not start", fmt.Sprintf(`
<h1>%s did not start</h1>
<p>Run the product from a terminal to see the full output:</p>
<pre>%s -home &lt;home&gt;</pre>
<h2>What happened</h2>
<pre>%s</pre>
<p class="muted">Binary: %s</p>`,
		html.EscapeString(productName), html.EscapeString(bin), html.EscapeString(err.Error()), html.EscapeString(bin)))
}

func page(title, body string) string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>` + html.EscapeString(title) +
		`</title><style>` + strings.TrimSpace(pageStyle) + `</style></head><body><main>` + body + `</main></body></html>`
}
