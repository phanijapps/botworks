package wardtools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"zbot/engine/einohand/lib/shellroute"
)

// A JSON argv file avoids Windows PowerShell 5.1 native argument quoting
// losses, while still passing pipeline input to the existing bridge client.
const powershellKarta = `
function karta {
    $argvFile = Join-Path $PSScriptRoot ("karta-argv-" + [Guid]::NewGuid().ToString("N") + ".json")
    try {
        $words = @($args | ForEach-Object { [string]$_ })
        $json = ConvertTo-Json -InputObject $words -Compress
        [IO.File]::WriteAllText($argvFile, $json, [Text.UTF8Encoding]::new($false))
        $mode = @()
        if ($env:KARTA_MODE) { $mode += $env:KARTA_MODE }
        $input | & $env:KARTA_BIN @mode --argv-file $argvFile
        $code = $LASTEXITCODE
    } finally {
        Remove-Item -LiteralPath $argvFile -ErrorAction SilentlyContinue
    }
    if ($code -ne 0) { Write-Error "karta exited with status $code" }
}
`

// The WSL script calls a Windows executable, not a socket in the Linux VM.
// Forward native bridge environment values through WSLENV at launch.
const wslKarta = `
karta() {
    local client
    client="$(wslpath -a -u "$KARTA_BIN")" || return
    if [ -n "$KARTA_MODE" ]; then
        "$client" "$KARTA_MODE" "$@"
    else
        "$client" "$@"
    fi
}
`

const powershellPrelude = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$OutputEncoding = [Text.UTF8Encoding]::new($false)
`

// shellCommand prepares only the selected interpreter. The calling shell
// tool still owns the working directory, environment, and output limits.
func shellCommand(ctx context.Context, route shellroute.Route, command, scriptDir, workDir string, bridged bool) (*exec.Cmd, func(), error) {
	if route.Name != shellroute.PowerShell && !route.WSL {
		return exec.CommandContext(ctx, route.Executable, "-lc", command), func() {}, nil
	}
	if scriptDir != "" {
		if err := os.MkdirAll(scriptDir, 0o700); err != nil {
			return nil, nil, err
		}
	}
	extension := "*.sh"
	body := command + "\n"
	if route.Name == shellroute.PowerShell {
		extension = "*.ps1"
		body = "\ufeff" + powershellPrelude
		if bridged {
			body += powershellKarta
		}
		body += command + "\nif (-not $?) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }\n"
	} else if bridged {
		body = wslKarta + body
	}
	file, err := os.CreateTemp(scriptDir, "shell-"+extension)
	if err != nil {
		return nil, nil, err
	}
	name := file.Name()
	cleanup := func() { _ = os.Remove(name) }
	_, writeErr := file.WriteString(body)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		cleanup()
		return nil, nil, fmt.Errorf("shell script: %w", errors.Join(writeErr, closeErr))
	}
	if route.Name == shellroute.PowerShell {
		return exec.CommandContext(ctx, route.Executable, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "RemoteSigned", "-File", name), cleanup, nil
	}
	// The script is a host-owned temporary file; WSL resolves its mounted
	// path without interpolating the model's command into the launcher.
	deadline, ok := ctx.Deadline()
	if !ok {
		cleanup()
		return nil, nil, fmt.Errorf("WSL shell requires a timeout")
	}
	// The guest's timeout stays active if Windows terminates wsl.exe.
	seconds := fmt.Sprintf("%.3fs", time.Until(deadline).Seconds())
	return exec.CommandContext(ctx, route.Executable, "--distribution", route.Distribution, "--exec", "/bin/bash", "-c", `dir="$(wslpath -a -u "$2")" && cd -- "$dir" && exec timeout -k 2s "$3" /bin/bash --noprofile --norc "$(wslpath -a -u "$1")"`, "botworks", filepath.ToSlash(name), filepath.ToSlash(workDir), seconds), cleanup, nil
}
