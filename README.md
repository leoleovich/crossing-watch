# Crossing Watch

[![Go 1.23+](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white)](https://github.com/leoleovich/crossing-watch/blob/main/go.mod)
[![Tests](https://github.com/leoleovich/crossing-watch/actions/workflows/ci.yml/badge.svg?branch=main&event=push)](https://github.com/leoleovich/crossing-watch/actions/workflows/ci.yml?query=branch%3Amain)

A mobile-first journey planner estimating road delays at five South Dublin DART level crossings: Lansdowne Road, Serpentine Avenue, Sandymount Avenue, Sydney Parade Avenue, and Merrion Gates.

The app estimates delays from public Irish Rail passenger-train data. It does **not** observe barrier state, guarantee open gaps, or model vehicle queues. Always obey crossing signals and barriers. Check the forecast before leaving, not while driving.

Choose a crossing to see the next 30 minutes without setting up a trip. Each predicted gate cycle includes at most one train per direction. If estimates are too close together, the forecast fits a 20-second reopening between cycles where the train timings allow it. If it cannot fit one, it shows no reopening time and explains the uncertainty once above the schedule. These are estimates, not live gate readings. **Check my arrival** is optional. **Share** sends only the app’s public address, never saved places or trip settings.

## Run locally

Requirements: Go 1.23 or newer. Node.js 24 is used by the UI regression tests.

```sh
go run .
```

Open [localhost:8080](http://127.0.0.1:8080), or use [demo mode](http://127.0.0.1:8080/?demo=1) with sample data. The default bind address is loopback. For mobile geolocation and installation, serve the app over HTTPS. There is no database or account requirement.

## Verify

```sh
go test -race ./...
go vet ./...
node --test testdata/barrier-ui.test.cjs
CGO_ENABLED=0 go build -trimpath -o crossing-watch .
```

The test suite uses synthetic train observations; CI does not need the live feed or secrets. After an observed train departure, the crossing estimator can use a consistent directional history where the feed does not indicate a conflict or hold. An overdue departure alone does not move the forecast forward with the clock. The app revises timing when observations or usable station predictions change. Gate reopening remains an estimate, not an observed state. CI runs on `main` and tests and builds only.

## Deploy on Linux

For an existing systemd-managed installation, clone the repository alongside your current installation and run the deployment script as the user who owns the checkout:

```sh
git clone --branch main --single-branch https://github.com/leoleovich/crossing-watch.git
cd crossing-watch
./deploy
```

If you previously made a single-branch clone of `master` or `deploy`, run this once in that existing checkout before deploying:

```sh
git remote set-branches origin main
git fetch origin
git switch --track origin/main
./deploy
```

Each later `./deploy` fast-forwards from `origin/main`. It skips an already installed commit, and it records commits that build to the same executable without restarting. For a changed executable it tests and builds, saves the previous binary, and restarts only the app service. If its local health check fails, it attempts to restore and restart the previous binary. Run as the checkout owner; the script uses sudo only for the install and restart. It requires Bash, Git, Go, curl, flock, and an existing systemd unit and binary. Override `GO_BIN`, `DEPLOY_BIN`, `DEPLOY_SERVICE`, or `DEPLOY_HEALTH_URL` if your installation uses different settings.

### Optional: automatic deploy from main

On an existing root-owned VPS checkout, install the timer once. This requires
`jq` in addition to the manual deploy dependencies.

```sh
cd ~/crossing-watch
git pull --ff-only origin main
sudo ./install-auto-deploy
```

The VPS checks every five minutes and deploys a new commit only when the exact
SHA on `main` has passed the repository’s push CI. It uses public GitHub reads,
no tokens or inbound SSH, and needs no running laptop. The trusted local deploy
runner builds with a non-login user, installs the binary, and uses the existing
health check and rollback. Enable it only if you trust everyone who can write
to `main`. It changes neither the app’s systemd unit nor Nginx.

```sh
systemctl list-timers crossing-watch-auto-deploy.timer
sudo journalctl -u crossing-watch-auto-deploy.service -n 50
sudo systemctl disable --now crossing-watch-auto-deploy.timer  # pause
sudo systemctl enable --now crossing-watch-auto-deploy.timer   # resume
```

## Privacy

Home and work coordinates are saved in the user's browser. Live location is optional. The optional routed estimate sends the origin and crossing coordinates to the routing provider only after confirmation; the local estimate needs no external routing call.

The source excludes server-specific configuration, credentials, and production captures. Keep any real diagnostics outside the checkout. Public diagnostic endpoints are intended for development; limit or block them at your reverse proxy if you do not want to expose feed internals to clients.
