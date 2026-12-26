# Local speech

Optional daemon-owned speech service. It manages local model profiles, adapter execution, cancellation and bounded ephemeral audio jobs. Native inference runs in a supervised Python child; the local HTTP adapter accepts loopback endpoints only. The package has no UI or agent-engine dependency. The server authorizes the stored assistant message before submitting text.
