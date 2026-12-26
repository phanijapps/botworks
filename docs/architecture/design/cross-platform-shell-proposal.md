---
id: docs.architecture.design.cross-platform-shell-proposal
title: Cross-platform shell tool routing
type: design
area: architecture
status: active
summary: Fix the interpreter selected for a shell tool call.
tags: [reference, memory, wards, hooks, prompts, chat]
updated: 2026-12-20
---
# Cross-platform shell tool routing

## Scope

Fix the interpreter selected for a shell tool call. Keep the existing
workspace resolution, command mediation, hooks, event records, output
handling, and timeout behavior. Installation and distribution remain a
separate work item.

The current Windows OS prompt already tells agents to use PowerShell
([os-windows.md](../../../engines/einohand/lib/config/seedassets/prompts/os-windows.md)),
but the ward shell always launches `bash -lc`
([shell.go](../../../agent-jk/wardtools/shell.go)). It does not distinguish
traditional Bash, native PowerShell, or WSL.

## Automatic startup detection

Detect the operating system and installed shell executables once at daemon
startup. On Windows, check whether `wsl.exe` has an initialized default
distribution and verify Bash availability. Keep the result in memory for
the lifetime of the daemon. Restarting Botworks refreshes it.

Expose tools whose interpreter was detected (retain the native command facade
for direct mediated karta commands if no interpreter exists):

| Tool | Linux/macOS | Windows |
|---|---|---|
| `bash` | Native Bash | WSL Bash, otherwise installed MSYS2/Git Bash |
| `powershell` | — | Native PowerShell 7 if installed, otherwise Windows PowerShell 5.1 |

When only one interpreter is present, the model gets one shell tool. When
both are present, the model can choose the appropriate tool. Both accept
the existing command, description and timeout arguments. PowerShell and
Bash commands have distinct tool descriptions.

## Minimal implementation

1. **Detect at boot.** Resolve absolute executable paths and WSL
   availability. Share the detected routes with the existing ward host
   and model-facing tool registration. Do not create persistent settings.
2. **Register and route.** Reuse the existing argument schema and
   capability dispatch. Register each detected tool under its language
   name, with the same command implementation. Map the tool name to its
   startup interpreter route and invoke it in the existing validated
   workspace. Native PowerShell uses a temporary script file so that
   multiline and long commands do not depend on Windows command-line
   length. WSL runs Bash explicitly in the discovered default
   distribution. Native Bash retains its existing invocation. A direct
   `karta ...` command follows the existing mediated capability path on
   every OS, regardless of the tool name.
3. **Verify.** Test the detected-tool matrix and real command execution
   on Linux, macOS, and Windows. Check that Windows without WSL offers
   PowerShell only unless an alternative Bash is installed; Windows with
   WSL offers both; Linux/macOS offers Bash. Verify cwd, output, exit
   code, timeout result, and direct mediated `karta` calls for both
   tools. Update the existing one-tool conformance tests to assert
   availability by platform.

The one-tool wire contract becomes a platform-dependent set of at most
two shell tools. This is the only intended model-facing contract change.
The existing capability remains the single underlying executor.

## Boundaries

The current per-command Windows timeout terminates the immediate process.
Script-internal `karta` calls use the existing host-local socket on agent
runs. PowerShell passes a structured argument file to the native bridge;
WSL invokes the Windows bridge client through interop. Quick Chat supports
direct mediated karta commands. Windows descendant-process management retains
the existing immediate-process behavior. WSL also runs the guest script under
its own timeout so a terminated Windows launcher cannot remove the guest deadline.

There is no settings UI, no shell configuration migration, and no
installer change in this slice.

## Separate distribution slice

The future distribution target is a Go-style terminal installation such as
an independently installable launcher obtained with `go install`. Native
database provisioning, embedded UI, companion executable packaging,
and versioned Go module paths belong to that separate slice.

## Evidence

The current Linux shell regression tests passed in the isolated worktree.
A local PowerShell 7.5.4 script-file probe passed for a workspace with
spaces and Unicode, file creation, stdout/stderr, nonzero exit status
and a roughly 64 KiB script. Native Windows checks passed for PowerShell 7
execution and timeout, and for scripted bridge calls under both PowerShell 7
and Windows PowerShell 5.1, including quoted JSON, Unicode and piped input.
The ward tool test binary cross-compiles for macOS and Windows.
Native WSL execution and macOS runtime validation remain open.

[Windows test run](https://github.com/phanijapps/botworks/actions/runs/50660553069).

- [PowerShell executable options](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_powershell_exe?view=powershell-5.1)
- [WSL command and filesystem interop](https://learn.microsoft.com/en-us/windows/wsl/interop)
