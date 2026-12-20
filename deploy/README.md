# Background Worker service examples

`hippora-background` runs the unified Background Worker ticker loop (see
`internal/consolidation/worker`). It reads the `background_worker` section of
the config file (`hippora-background -config <file>`), or use `-once` for a
single tick (cron).

## systemd

    sudo cp deploy/hippora-background.service /etc/systemd/system/
    sudo systemctl enable --now hippora-background

## launchd (macOS)

    cp deploy/com.hippora.background-worker.plist ~/Library/LaunchAgents/
    # edit the config path and binary path first
    launchctl load ~/Library/LaunchAgents/com.hippora.background-worker.plist

## In-process (hippora-core)

Alternatively set `background_worker.enabled: true` in the config: the Core
HTTP runtime (`cmd/hippora-core`) starts the worker ticker in-process and stops
it on shutdown. The default is `false` (no background work unless opted in).
