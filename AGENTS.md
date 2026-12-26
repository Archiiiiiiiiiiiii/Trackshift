# Engineering rules for TrackShift

- Accuracy and source integrity outrank throughput. Keep the ordinary path small, deterministic, bounded and offline. Do not introduce cloud APIs, mandatory scans, ML runtimes, GPU requirements or Node at runtime.
- Copy the selected original video packets without re-encoding. Explicitly map exactly one video from A and one German audio stream from B. Keep their source roles authoritative. No automatic editorial changes, trimming, stretching or audio re-encoding.
- Use actual presentation timestamps. Normalize against each source's first video PTS, preserving B's audio lead or delay. Positive offset delays B. Metadata and historical statistics only order hypotheses. Never allow them to authorize a match.
- Require independent, informative evidence across the timeline. Retain contradictory measurements. Route uncertainties, unknown targets and validation failures to review. Document measurement limits honestly.
- Treat files as valuable. Constrain paths, disallow symlink escapes, recheck file identity, avoid shell interpolation, prevent overwrites and journal irreversible steps. Publish only validated output on the destination filesystem. Archive only after publication. Verify cross-device copies before source removal.
- Never recursively delete an archive. Only explicitly approved, identity-checked, tracked originals may be permanently deleted. Avoid modifying live media during tests. Require authentication for privileged operations.
- Keep the queue recoverable and independent of browser sessions. Preserve existing database rows when migrating. Keep logs free of credentials.
- Operator-facing UI and instructions are in German. Include every runtime asset locally. Use Go, FFmpeg, FFprobe, SQLite and standard browser features.
- Run `go fmt ./...`, `go vet ./...` and `go test -count=1 ./...` with FFmpeg on PATH. Use `sh scripts/verify.sh` for the benchmarks. Validate packet hashes and independent synthetic audio events, both offset signs, false approvals, restart and deletion behavior. Never relax a safety threshold to hide a failing test.
- Do not publish images, push commits, upload files or use private media without explicit authorization.
