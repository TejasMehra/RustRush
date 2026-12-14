#!/bin/sh
set -eu
umask 077

usage() {
    cat <<'EOF'
Usage: install.sh [--version VERSION] [--bin-dir DIRECTORY] [--help]

Install a published RustRush release for macOS or Linux (amd64 or arm64).
Without --version, the latest stable published GitHub release is selected;
prereleases require --version (for example, v0.1.0-alpha.1).
VERSION is the exact release tag and archive version (for example, v1.2.3).
The default installation directory is $HOME/.local/bin.
The installer verifies SHA256SUMS before installing and never runs the binary.
Checksums detect corruption but do not independently authenticate the publisher.
EOF
}

die() {
    printf 'install: %s\n' "$*" >&2
    exit 1
}

version=
bin_dir=
while [ "$#" -gt 0 ]; do
    case $1 in
        --help) usage; exit 0 ;;
        --version|--bin-dir)
            option=$1
            [ "$#" -ge 2 ] || die "$option requires a value"
            [ -n "$2" ] || die "$option requires a nonempty value"
            case $option in
                --version) version=$2 ;;
                --bin-dir) bin_dir=$2 ;;
            esac
            shift 2
            ;;
        *) die "unknown option: $1 (see --help)" ;;
    esac
done

if [ -z "$bin_dir" ]; then
    [ -n "${HOME:-}" ] || die 'HOME is unset; specify --bin-dir'
    bin_dir=$HOME/.local/bin
fi
case $bin_dir in
    /*) ;;
    *) bin_dir=./$bin_dir ;;
esac

for tool in curl uname tar awk sed mktemp mkdir cp chmod mv; do
    command -v "$tool" >/dev/null 2>&1 || die "required command not found: $tool"
done
if command -v sha256sum >/dev/null 2>&1; then
    hash_tool=sha256sum
elif command -v shasum >/dev/null 2>&1; then
    hash_tool=shasum
else
    die 'required command not found: sha256sum or shasum'
fi

os_name=$(uname -s) || die 'could not determine operating system'
arch_name=$(uname -m) || die 'could not determine architecture'
case $os_name in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) die "unsupported operating system: $os_name" ;;
esac
case $arch_name in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) die "unsupported architecture: $arch_name" ;;
esac

work_dir=
install_tmp=
cleanup() {
    [ -z "$install_tmp" ] || rm -f "$install_tmp"
    [ -z "$work_dir" ] || rm -rf "$work_dir"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
work_dir=$(mktemp -d "${TMPDIR:-/tmp}/rustrush-install.XXXXXXXXXX") ||
    die 'could not create temporary directory'

fetch() {
    curl --disable --fail --silent --show-error --location --proto '=https' \
        --proto-redir '=https' --output "$2" "$1" ||
        die "download failed: $1"
}

if [ -z "$version" ]; then
    fetch 'https://api.github.com/repos/TejasMehra/RustRush/releases/latest' "$work_dir/release.json"
    version=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$work_dir/release.json")
fi
case $version in
    ''|[!A-Za-z0-9]*|*[!A-Za-z0-9._+-]*)
        die 'invalid release version or latest release tag' ;;
esac

archive=rustrush_${version}_${os}_${arch}.tar.gz
base_url=https://github.com/TejasMehra/RustRush/releases/download/$version
fetch "$base_url/SHA256SUMS" "$work_dir/SHA256SUMS"
fetch "$base_url/$archive" "$work_dir/$archive"

# Accept exactly one sha256sum-format entry for the exact archive name.
expected=$(awk -v file="$archive" '
    length($1) == 64 && $1 ~ /^[[:xdigit:]]+$/ &&
    (substr($0, 65, 2) == "  " || substr($0, 65, 2) == " *") &&
    substr($0, 67) == file { count++; hash = tolower($1) }
    END { if (count == 1) print hash; else exit 1 }
' "$work_dir/SHA256SUMS") || die "missing or ambiguous checksum for $archive"
if [ "$hash_tool" = sha256sum ]; then
    actual=$(sha256sum < "$work_dir/$archive") || die 'could not calculate checksum'
else
    actual=$(shasum -a 256 < "$work_dir/$archive") || die 'could not calculate checksum'
fi
actual=${actual%% *}
[ "$actual" = "$expected" ] || die "checksum verification failed for $archive"

# Extract only the expected root member to stdout; never unpack archive paths.
tar -tzf "$work_dir/$archive" > "$work_dir/members" || die 'could not list archive'
awk '$0 == "rustrush" { count++ } END { exit count != 1 }' "$work_dir/members" ||
    die 'archive must contain exactly one root rustrush member'
tar -xOzf "$work_dir/$archive" rustrush > "$work_dir/rustrush" ||
    die 'could not extract rustrush from archive'
[ -s "$work_dir/rustrush" ] || die 'archive contains an empty rustrush binary'

mkdir -p "$bin_dir" || die "could not create installation directory: $bin_dir"
[ ! -d "$bin_dir/rustrush" ] || die "destination is a directory: $bin_dir/rustrush"
install_tmp=$(mktemp "$bin_dir/.rustrush.XXXXXXXXXX") ||
    die "could not create temporary file in: $bin_dir"
cp "$work_dir/rustrush" "$install_tmp" || die 'could not copy binary'
chmod 755 "$install_tmp" || die 'could not make binary executable'
mv -f "$install_tmp" "$bin_dir/rustrush" || die "could not install to: $bin_dir"
install_tmp=
printf 'Installed RustRush %s to %s/rustrush\n' "$version" "$bin_dir"
case :${PATH:-}: in
    *:"$bin_dir":*) ;;
    *) printf 'Add %s to your PATH to run rustrush.\n' "$bin_dir" ;;
esac
