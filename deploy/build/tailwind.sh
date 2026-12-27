#!/bin/sh
# Shared by Make and Task. An offline build can reuse the pinned embedded CSS.
set -eu

action=$1
compiler=$2
version=$3
output=internal/control/web/static/app.css
signin=internal/control/web/static/signin.css

matches_version() {
    [ -x "$1" ] && "$1" --help 2>/dev/null | awk -v version="$version" '
        /tailwindcss/ && $NF == version { found = 1 }
        END { exit !found }
    '
}

download() {
    mkdir -p "$(dirname "$compiler")"
    case "$(uname -s)" in
        Darwin) os=macos ;;
        Linux) os=linux ;;
        *) echo "Unsupported Tailwind OS" >&2; return 1 ;;
    esac
    case "$(uname -m)" in
        x86_64|amd64) arch=x64 ;;
        arm64|aarch64) arch=arm64 ;;
        *) echo "Unsupported Tailwind architecture" >&2; return 1 ;;
    esac
    tmp=$(mktemp "${compiler}.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 -o "$tmp" \
        "https://github.com/tailwindlabs/tailwindcss/releases/download/$version/tailwindcss-$os-$arch" &&
        chmod +x "$tmp" && matches_version "$tmp" && mv -f "$tmp" "$compiler"
}

case "$action" in download|build) ;; *) exit 2 ;; esac
if ! matches_version "$compiler"; then
    if ! download; then
        if [ -s "$output" ] && [ -s "$signin" ] && grep -Fq "tailwindcss $version |" "$output"; then
            echo "Tailwind $version unavailable; keeping the embedded CSS." >&2
            exit 0
        fi
        echo "Neither Tailwind $version nor matching embedded CSS is available." >&2
        exit 1
    fi
fi
if [ "$action" = build ]; then
    export BROWSERSLIST_IGNORE_OLD_DATA=1
    "$compiler" -i internal/control/web/assets/input.css -o "$output" --minify
    # Sign-in and error pages load this instead of the panel's stylesheet.
    "$compiler" -i internal/control/web/assets/signin.css -o "$signin" --minify
fi
