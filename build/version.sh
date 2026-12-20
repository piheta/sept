#!/bin/sh
# Puts a version into the files that operating systems read it from.
# Usage: build/version.sh 1.2.3
set -eu
cd "$(dirname "$0")"
full=$1
short=${full%%-*} # these only take numbers
case $short in *[!0-9.]* | '') echo "not a version: $full" >&2; exit 1 ;; esac
for file in darwin/Info.plist windows/info.json windows/wails.exe.manifest linux/nfpm/nfpm.yaml; do
  sed "s/0\.1\.0/$short/g" "$file" > "$file.new"
  cat "$file.new" > "$file"
  rm "$file.new"
done
