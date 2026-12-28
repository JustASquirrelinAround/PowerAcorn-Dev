#!/bin/bash
# Stop at the export boundary. No network, guest, or elevated commands.
set -euo pipefail
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
export TMPDIR="$scratch" PATH="$scratch:$PATH"
cat > "$scratch/timeout" <<'STUB'
#!/bin/bash
set -eu
[[ $1 == --kill-after=10s && $2 == 3m && $4 == tests/distributions/bootstrap.sh ]]
echo "$6" >> "$TMPDIR/attempts"
if [[ $6 == *-retry ]]; then exit "$SECOND"; fi
exit "$FIRST"
STUB
cat > "$scratch/docker" <<'STUB'
#!/bin/bash
echo "$*" >> "$TMPDIR/docker.log"
STUB
printf '#!/bin/bash\nexit 42\n' > "$scratch/sudo"
chmod +x "$scratch"/{timeout,docker,sudo}
check() {
    local result=0
    : > "$scratch/attempts"
    : > "$scratch/docker.log"
    FIRST=$1 SECOND=$2 bash tests/distributions/run.sh fixture > "$scratch/log" || result=$?
    [[ $result == "$3" && $(wc -l < "$scratch/attempts") == "$4" ]]
    if [[ $4 == 2 ]]; then
        first=$(head -1 "$scratch/attempts")
        grep -Fxq "rm -f $first" "$scratch/docker.log"
        grep -Fxq "$first-retry" "$scratch/attempts"
    fi
}
check 0 0 42 1
check 124 0 42 2
check 1 2 2 2
