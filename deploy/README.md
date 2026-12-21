# Background Worker

The unified Background Worker runs **in-process by default** in `hippora-core`.
`background_worker.enabled` defaults to `true` (see `config.example.yaml`), so
starting the Core HTTP service starts the worker ticker automatically:

    hippora-core -config ~/.hippora/config.yaml

To disable it, set `background_worker.enabled: false` in the config.

`background_worker.interval` (default `1m`) controls the tick. The tasks
(lifecycle / index / expire / decay, plus opt-in dedup / conflict /
consolidation) are configured under `background_worker.tasks`.

## Note

There is no separate `hippora-background` binary. The worker is part of the
Core service; one process is sufficient.
