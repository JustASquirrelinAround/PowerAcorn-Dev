#!/bin/bash
# Exercise the actual push comparison using a throwaway repository.
set -euo pipefail
check="$PWD/.github/check-scope.sh"
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
cd "$scratch"
git init -q
git config user.name Fixture
git config user.email fixture@example.invalid
git commit -qm initial --allow-empty
base=$(git rev-parse HEAD)
expect_scope() {
    local actual
    actual=$(bash "$check" "$2")
    if [[ $actual != "$1" ]]; then
        echo "Expected $1, got $actual for $2..HEAD" >&2
        exit 1
    fi
}
change() {
    mkdir -p "$(dirname "$1")"
    echo update >> "$1"
    git add -- "$1"
    git commit -qm update
}
expect_scope full "$base"
change docs/DESIGN.md
expect_scope full "$base"
change ui/src/App.tsx
expect_scope ui "$base"
change ui/src/theme.css
change ui/tests/states.spec.ts
change internal/web/dist/assets/index-build.js
change internal/web/dist/index.html
change internal/web/dist/signin.css
change docs/screenshots/visual-review/sidebar.png
change docs/DESIGN.md
change README.md
expect_scope ui "$base"
expect_scope full ""
expect_scope full 0000000000000000000000000000000000000000
for file in internal/web/server.go internal/web/dist/backend.go ui/brand.go ui/package-lock.json packaging/sequence \
    install.sh .github/workflows/native.yml packaging/preview/source unknown; do
    base=$(git rev-parse HEAD)
    change "$file"
    change ui/public/signin.css
    expect_scope full "$base"
done
base=$(git rev-parse HEAD)
git mv unknown ui/src/moved.ts
git commit -qm rename
expect_scope full "$base"
