# cmd/karta

The run bridge's client binary (`karta-bridge`, 20): three lines of `main` over
`daemon/kartaclient`. A script's `karta` call runs it; it dials the run's
socket, prints the engine's reply, exits with its code. Built beside the
product by `task build:agent-jk` and by the conformance driver;
the product binary's `__karta` mode is the fallback.
