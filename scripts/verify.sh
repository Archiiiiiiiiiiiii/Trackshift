#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
go mod verify
go vet ./...
go test -count=1 -v ./...
TRACKSHIFT_BENCH=1 go test -count=1 -p 1 -v -run 'TestThroughput|TestMeasurements' ./internal/jobs ./internal/media
