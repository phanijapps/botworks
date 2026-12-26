# ChatGPT authorization

Implements the official open-source OAuth authorization-code flow. Owns one
bounded in-memory authorization attempt, its dedicated loopback listener, the
system-browser launch and verification of the signed ID token. Persists only
through modelaccounts.Store. No daemon or UI imports and no inference here.

New creates the production service with fixed OpenAI endpoints. Begin accepts
an already-authorized host operator's request. Poll and Cancel expose only
sanitized attempt metadata. Close stops the listener and cancels pending work.
The daemon readiness fence remains closed until the complete runtime is wired.

The launcher omits optional retained identity hints to avoid credentials in
OS process arguments. Returning sign-ins use the immutable issued client and
verify the same signed subject. An invalid grant gets one fresh code flow
within the original attempt deadline. Recoverable failures can retry the
issued client within that deadline; a verified retry must preserve its subject.
