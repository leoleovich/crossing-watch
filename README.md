# Crossing Watch

[![Go 1.23+](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white)](https://github.com/leoleovich/crossing-watch/blob/main/go.mod)
[![Tests](https://github.com/leoleovich/crossing-watch/actions/workflows/ci.yml/badge.svg?branch=main&event=push)](https://github.com/leoleovich/crossing-watch/actions/workflows/ci.yml?query=branch%3Amain)

**[Open the live Crossing Watch app](https://crossingwatch.ie/)**

A mobile-first forecast estimating road delays at five South Dublin DART level crossings: Lansdowne Road, Serpentine Avenue, Sandymount Avenue, Sydney Parade Avenue, and Merrion Gates.

The app estimates delays from public Irish Rail passenger-train data. It does **not** observe barrier state, guarantee open gaps, or model vehicle queues. Always obey crossing signals and barriers. Check the forecast before leaving, not while driving.

Choose a crossing to see the next 30 minutes without setting up a trip. A forecast does not show a reopening between train passages less than 60 seconds apart. A larger gap may fit an estimated reopening after accounting for barrier movement and minimum closure duration. These timings are forecast assumptions, not measured railway operating rules. Same-direction trains are evaluated separately; a positively identified non-stopping service closely followed by a DART can share a delay, including a rare three-train cycle with an opposing service. When fitting a gap would compress a forecast closure below the minimum modelled duration, the app leaves the estimates overlapping rather than claiming a reopening. **Share** sends only the app’s public address. A short missing update can use the train's previous forecast or a learned travel time after a confirmed departure.

On a brief feed interruption, the live poll retries sooner and the app can show a last known forecast for up to five minutes from its original issue time. It is labelled **Last forecast**; expired estimates disappear and are not extended as if new train data had arrived.

## Track positions

The model measures along the [NTA Irish Rail GTFS](https://data.gov.ie/dataset/nta-gtfs) DART route shape, using Dublin Pearse as zero. Level-crossing intersections and mapped stop positions are projected onto that rail polyline, rather than measured as straight-line distances. Crossing and stop-position mapping © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright). Adjacent track shapes give consistent crossing positions; these are mapped station reference points, not train-specific stopping or signalling points.

| Crossing | Distance along track from Pearse | Mapped adjacent station reference |
| --- | ---: | --- |
| Lansdowne Road | 1,647 m | 16 m north of Lansdowne Road |
| Serpentine Avenue | 2,141 m | 478 m south of Lansdowne Road, 378 m north of Sandymount |
| Sandymount Avenue | 2,535 m | 16 m south of Sandymount |
| Sydney Parade Avenue | 3,506 m | 21 m north of Sydney Parade |
| Merrion Gates | 4,183 m | 656 m south of Sydney Parade, 963 m north of Booterstown |

## Run locally

Requirements: Go 1.23 or newer. Node.js 24 is used by the UI regression tests.

```sh
go run .
```

Open [localhost:8080](http://127.0.0.1:8080), or use [demo mode](http://127.0.0.1:8080/?demo=1) with sample data. The default bind address is loopback. For mobile installation, serve the app over HTTPS. There is no database or account requirement.

## Verify

```sh
go test -race ./...
go vet ./...
node --test testdata/barrier-ui.test.cjs
CGO_ENABLED=0 go build -trimpath -o crossing-watch .
```

The test suite uses synthetic train observations; CI does not need the live feed or secrets. After an observed train departure, the crossing estimator can use a consistent directional history where the feed does not indicate a conflict or hold. An overdue departure alone does not move the forecast forward with the clock. The app revises timing when observations or usable station predictions change. Gate reopening remains an estimate, not an observed state. CI runs on `main` and tests and builds only.

For a field replay, compare the last forecast actually issued before an observation, and the forecasts available 5 and 10 minutes earlier. Score closing time, reopening time, train count, and any predicted gap separately. Use the crossing where the observer stood, not the one selected on their phone. An Irish Rail movement can check the estimated train passage, but measured gate times are needed to check the closure itself. Missing observations or outages don’t count as a match. Keep field captures private.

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

## Closure reports

The most recent unambiguous estimate remains under the chart for two minutes. Observers can report the actual closing and reopening minutes. The form defaults to the estimated times and uses Dublin time. A report is an unverified observation for later comparison, not a live barrier reading, and cannot change forecasts.

Reports are kept in process memory until the next restart, capped at 256 reports and 24 hours. No report files are written. Public debug endpoints never include individual reports.

To fetch reports privately, configure an Ed25519 public key in `CW_REPORT_DEBUG_PUBLIC_KEY` (32 raw bytes, base64url without padding). Use HTTPS and send `Authorization: CrossingReport <Unix seconds>.<base64url signature>` to `/api/debug?view=closure-reports`. Sign the bytes `crossing-watch: read closure reports`, followed by a newline and the Unix timestamp, with no trailing newline. Signatures expire after 30 seconds. The private key never goes on the server. The report view is disabled without a public key, while submitting reports still works. Capture reports to a private dataset before restarting the app if you need to retain them longer.

## Privacy

The app now saves only the chosen crossing on the device. It does not use any former saved trip locations. A submitted report records the crossing, prediction times and observed times, not names, device location or IP addresses. Ordinary hosting access logs are separate from submitted reports.

The source excludes server-specific configuration, credentials, and production captures. Keep real diagnostics outside the checkout. Public diagnostic endpoints are intended for development; limit or block them at your reverse proxy if you do not want to expose feed internals to clients.
