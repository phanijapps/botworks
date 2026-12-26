# Karta frontend

Karta's Svelte SPA runs in the browser and the desktop window. See the
[frontend guide](../../FRONTEND.md) for the component map and the
[scoped instructions](AGENTS.md) for import boundaries and test conventions.

## Development

From the repository root, install dependencies and start the Vite dev server.

```sh
(cd agent-jk/ui && pnpm install --frozen-lockfile)
task dev
```

Open http://127.0.0.1:9245. The dev server proxies daemon requests to
http://127.0.0.1:8787 by default. Set `ZBOTD_URL` to use another daemon.
Use `task build:agent-jk` followed by `task dev:all` to run the product and
dev server together.

## Verification

```sh
(cd agent-jk/ui && pnpm exec playwright install chromium)
task check:frontend
task test:frontend
```

The browser tests mock daemon routes. See [Reliability](../../RELIABILITY.md)
for the desktop and backend checks. With the dev server running,
[workspace captures](tests/_live/workspace-shots.mjs) and
[theme captures](tests/_live/theme-shots.mjs) write screenshots to
`test-results/` using mock data.

The original aesthetic reference was Open WebUI commit
`0666e59d26a4d056e0bacee41742486badd71cf8`. Karta's components and CSS were
authored independently. See [Third-party notices](THIRD_PARTY_NOTICES.md).
