# Contributing to Frequency

Frequency is licensed under **GNU AGPL-3.0**. Contributions—especially new 1-file data feed connectors—are welcome.

## Adding a New Feed Connector (1-File PR)

1. Create a new file in `internal/feeds/<region>_<source>.go`.
2. Implement `feeds.FeedConnector` (`Meta()` and `Fetch(ctx, client)`):
   - Always set accurate `LicenseTier` (`OPEN_COMMERCIAL`, `SHARE_ALIKE`, `ATTRIBUTION_OR_KEY`, or `NON_COMMERCIAL`) and `LicenseName`.
   - Use `feeds.NewRequest(ctx, url)` so upstream operators see a transparent User-Agent.
   - Use `feeds.PtrFloat(lat)` / `feeds.PtrFloat(lon)` only when coordinates are genuinely known—never default missing coordinates to `0, 0`.
3. Register your connector in `internal/feeds/registry.go`.
4. Run `go test ./...` and verify live ingestion locally with `go run ./cmd/frequency`.
