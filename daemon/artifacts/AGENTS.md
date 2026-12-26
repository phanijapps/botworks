# Artifact publishing
Owns the local catalog, immutable file revisions and feature policy. Accepts bounded readers from approved engine publication, never arbitrary filesystem paths from clients. The daemon uses the service for catalog and content access; the engine sees only the domain seam. Files are stored beneath the daemon home. Publication commits before the receipt is returned.

Office and interactive preview workers have read-only source access, bounded scratch storage and systemd resource limits. Guest links are managed independently of the daemon transport and only the dedicated listener accepts tokens.

First-page PNGs use the same network-isolated resource-limited worker model as Office conversion. The thumbnail queue, output and in-memory revision cache are bounded and policy changes cancel admitted work. Guest Markdown is rendered with raw HTML disabled and a restrictive CSP on the existing token-scoped listener.
