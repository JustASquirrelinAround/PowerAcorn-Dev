#!/bin/bash
# Only a known, complete branch push can take the shorter UI path.
set -euo pipefail
base=${1:-}
if [[ ! $base =~ ^[0-9a-f]{40}$ ]] || ! git cat-file -e "$base^{commit}" 2>/dev/null; then
    echo full
    exit 0
fi

# Check the entire push, including the old path of any rename. Unknown inputs
# (including Go code, build configuration, lockfiles and release pins) stay full.
if git diff --quiet --no-renames "$base" HEAD -- . \
    ':(exclude,glob)ui/src/**/*.tsx' ':(exclude,glob)ui/src/**/*.ts' \
    ':(exclude,glob)ui/src/**/*.css' ':(exclude,glob)ui/tests/**/*.ts' \
    ':(exclude)ui/index.html' ':(exclude)ui/public/signin.css' ':(exclude)ui/public/theme.js' \
    ':(exclude,glob)internal/web/dist/**/*.js' ':(exclude,glob)internal/web/dist/**/*.css' \
    ':(exclude)internal/web/dist/index.html' ':(exclude)README.md' \
    ':(exclude,glob)docs/**/*.md' ':(exclude,glob)docs/screenshots/**/*.png' &&
    [[ -n $(git diff --name-only --no-renames "$base" HEAD -- ui internal/web/dist) ]]; then
    echo ui
else
    echo full
fi
