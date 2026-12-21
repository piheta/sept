#!/bin/sh
# Puts a version into the files that operating systems read it from.
# Usage: build/version.sh 1.2.3
set -eu
cd "$(dirname "$0")"
full=$1
# The version also ends up in build commands, so nothing but a plain version
# such as 1.2.3 or 1.2.3-rc.1 may get through.
if ! printf '%s\n' "$full" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?'; then
  echo "not a version: $full" >&2
  exit 1
fi
short=${full%%-*} # these only take numbers
for file in darwin/Info.plist windows/info.json windows/wails.exe.manifest linux/nfpm/nfpm.yaml; do
  sed "s/0\.1\.0/$short/g" "$file" > "$file.new"
  cat "$file.new" > "$file"
  rm "$file.new"
done
