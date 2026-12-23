"""Extract only signed-index Debian 12 or 13 packages for the offline guest."""

from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
import hashlib
import lzma
import re
import subprocess
import sys
from pathlib import Path

release = Path("Release").read_text()
if not re.search(r"^Codename: " + re.escape(sys.argv[2]) + r"$", release, re.M):
    raise ValueError("Unexpected Debian suite")
# Stable releases may omit Valid-Until. Reject expired or malformed limits.
for line in release.splitlines():
    if line.startswith("Valid-Until:"):
        expiry = parsedate_to_datetime(line.partition(":")[2].strip())
        if expiry.tzinfo is None or expiry <= datetime.now(timezone.utc):
            raise ValueError("Expired Debian package index")

packages = {}
with lzma.open("Packages.xz", "rt") as index:
    for record in index.read().split("\n\n"):
        fields = dict(re.findall(r"^(\S+?): (.+)$", record, re.M))
        if "Package" in fields:
            packages[fields["Package"]] = fields

kernel = packages["linux-image-" + sys.argv[1]]["Depends"].split()[0]
needed = [kernel, "busybox-static", "nut-client", "nut-server", "systemd",
          "dbus-daemon", "dbus-bin", "libpam-modules", "libpam-runtime",
          "libpam-systemd", "libnss-systemd", "zlib1g"]
for name in needed:
    package = packages[name]
    for kind in ("Depends", "Pre-Depends"):
        for dependency in package.get(kind, "").split(", "):
            item = dependency.split(" ")[0]
            if item.startswith("lib") and item in packages and item not in needed:
                needed.append(item)
    url = "https://deb.debian.org/debian/" + package["Filename"]
    subprocess.run(["curl", "-fsSL", "--retry", "2", url, "-o", "package.deb"], check=True)
    with Path("package.deb").open("rb") as file:
        if hashlib.file_digest(file, "sha256").hexdigest() != package["SHA256"]:
            raise ValueError("Unexpected package hash for " + name)
    destination = "linux" if name == kernel else "guest"
    subprocess.run(["dpkg-deb", "-x", "package.deb", destination], check=True)
