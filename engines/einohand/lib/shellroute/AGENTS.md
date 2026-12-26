# Shell routes

Detects the host's available Bash, PowerShell and WSL executables once per
daemon process. The engine uses the same routes to advertise tool names
that the ward shell uses to execute commands. This package owns discovery
only, uses the standard library and does not read user configuration.
