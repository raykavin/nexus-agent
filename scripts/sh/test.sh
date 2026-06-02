#!/usr/bin/env bash
set -euo pipefail

echo "Running all tests with verbose output and race detector..."
go test -v -race ./...

echo "Running README path validation..."
scripts/sh/check-readme-paths.sh

echo "All checks passed successfully!"
