#!/bin/sh
# verify.sh runs every check a change must pass before it is committed.
# CI runs it too (see .github/workflows/ci.yml). The database tests run
# when FEEDBACK_TEST_DATABASE_URL is set, and are skipped otherwise.
set -eu

cd "$(dirname "$0")/.."

unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "Go files require formatting:"
  echo "$unformatted"
  exit 1
fi

# go.mod and go.sum must already be tidy.
go mod tidy -diff

go vet ./...
go test -race -cover ./...

pnpm -C web install --frozen-lockfile
pnpm -C web typecheck
pnpm -C web test
