# Build and deploy FileBrowser from this PC

Run either command from the repository root in PowerShell 7.

## How the build works

```text
Vue frontend ── Node.js + Vite ──► Compiled website
                                         │
Go backend ──────────────────────────────┤
                                         ▼
                                    Go compiler
                                         │
                                         ▼
                                   filebrowser.exe
```

The script uses the Windows installations of Go in `C:\Program Files\Go` and Node.js in `C:\Program Files\nodejs`, together with npm and Git. Node runs the frontend tests and Vite build. Go embeds the website into the executable, so the server needs neither Go nor Node.js.

## Build and test locally

```powershell
.\Build-FileBrowser.ps1
```

The script creates `bin\filebrowser.exe` in the repository. Git ignores this directory. The server keeps running untouched.

## Build, test, and deploy

```powershell
.\Build-FileBrowser.ps1 -Deploy
```

This rebuilds everything, so you can skip the first command. It includes your saved edits, even before a commit. It never commits or pushes.

1. The script runs the frontend tests and production build in `frontend`.
2. It embeds the frontend in the Go executable using the analytics build tag and CGO disabled.
3. It stages the binary via `\\Doug-Server\Tools\FileBrowser` (the same location as `Y:\FileBrowser`) and checks its SHA-256 hash.
4. Through PowerShell remoting, it backs up the executable under `C:\Tools\FileBrowser\backup-<timestamp>` on Doug-Server, stops FileBrowserQuantum, swaps the executable, and starts the service.
5. It checks the local health endpoint on port 3923 for up to 60 seconds. If the replacement or startup fails, it restores the prior executable and restarts the service. The backup covers only the executable.

Wait for **FileBrowserQuantum is healthy**. Refresh FileBrowser with **Ctrl+F5**. The deployment requires write access to the share and permission to manage the service through PowerShell remoting.
