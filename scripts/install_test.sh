#!/bin/sh
set -eu
umask 077

script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
test_dir=$(mktemp -d "$script_dir/.install-test.XXXXXXXXXX")
trap 'rm -rf "$test_dir"' EXIT
trap 'exit 1' HUP INT TERM
mkdir -p "$test_dir/mock" "$test_dir/fixtures" "$test_dir/archive" "$test_dir/tmp" "$test_dir/home"

cat > "$test_dir/mock/uname" <<'EOF'
#!/bin/sh
[ "${FAIL_UNAME:-0}" = 0 ] || exit 1
case $1 in
    -s) printf '%s\n' "$MOCK_OS" ;;
    -m) printf '%s\n' "$MOCK_ARCH" ;;
    *) exit 1 ;;
esac
EOF
cat > "$test_dir/mock/curl" <<'EOF'
#!/bin/sh
[ "$1" = --disable ] || exit 1
shift
proto=0
redirect_proto=0
output=
url=
while [ "$#" -gt 0 ]; do
    case $1 in
        --fail|--silent|--show-error|--location) shift ;;
        --proto) [ "$2" = '=https' ] || exit 1; proto=1; shift 2 ;;
        --proto-redir) [ "$2" = '=https' ] || exit 1; redirect_proto=1; shift 2 ;;
        --output) output=$2; shift 2 ;;
        https://*) url=$1; shift ;;
        *) exit 1 ;;
    esac
done
[ "$proto" = 1 ] && [ "$redirect_proto" = 1 ] && [ -n "$output" ] || exit 1
printf '%s\n' "$url" >> "$CURL_LOG"
case $url in
    https://api.github.com/repos/TejasMehra/RustRush/releases/latest)
        cp "$FIXTURES/release.json" "$output" ;;
    https://github.com/TejasMehra/RustRush/releases/download/*/*)
        cp "$FIXTURES/${url##*/}" "$output" ;;
    *) exit 1 ;;
esac
EOF
chmod +x "$test_dir/mock/uname" "$test_dir/mock/curl"
PATH=$test_dir/mock:$PATH
HOME=$test_dir/home
TMPDIR=$test_dir/tmp
FIXTURES=$test_dir/fixtures
CURL_LOG=$test_dir/curl.log
MOCK_OS=Linux
MOCK_ARCH=x86_64
export PATH HOME TMPDIR FIXTURES CURL_LOG MOCK_OS MOCK_ARCH
installer=$script_dir/install.sh
output=$test_dir/output
bin=$test_dir/bin

fail() {
    printf 'FAIL: %s\n' "$*" >&2
    [ ! -f "$output" ] || cat "$output" >&2
    exit 1
}

run() {
    sh "$installer" "$@" > "$output" 2>&1
}

expect_failure() {
    message=$1
    shift
    if run "$@"; then fail "unexpected success: $message"; fi
    grep -F "$message" "$output" >/dev/null || fail "missing error: $message"
}

checksum() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{ print $1 }'
    else
        shasum -a 256 "$1" | awk '{ print $1 }'
    fi
}

make_fixture() {
    fixture_version=${3:-v1.2.3}
    archive=rustrush_${fixture_version}_${1}_${2}.tar.gz
    tar -czf "$FIXTURES/$archive" -C "$test_dir/archive" rustrush
    hash=$(checksum "$FIXTURES/$archive")
    printf '%s  %s\n' "$hash" "$archive" > "$FIXTURES/SHA256SUMS"
}

printf '#!/bin/sh\nexit 42\n' > "$test_dir/archive/rustrush"
printf '{\n  "tag_name": "v1.2.3",\n  "name": "release"\n}\n' > "$FIXTURES/release.json"
: > "$CURL_LOG"

# Both operating systems, architecture spellings, and explicit release tags.
for platform in 'Linux x86_64 linux amd64' 'Linux aarch64 linux arm64' \
                'Darwin amd64 darwin amd64' 'Darwin arm64 darwin arm64'; do
    set -- $platform
    MOCK_OS=$1 MOCK_ARCH=$2
    export MOCK_OS MOCK_ARCH
    make_fixture "$3" "$4"
    run --version v1.2.3 --bin-dir "$bin" || fail "installation on $platform"
    cmp "$test_dir/archive/rustrush" "$bin/rustrush" || fail 'installed content differs'
    [ -x "$bin/rustrush" ] || fail 'installed file is not executable'
    grep -F 'Add ' "$output" >/dev/null || fail 'missing PATH guidance'
done
if grep -F 'api.github.com' "$CURL_LOG" >/dev/null; then fail 'explicit version queried latest API'; fi

MOCK_OS=Linux MOCK_ARCH=x86_64
export MOCK_OS MOCK_ARCH
: > "$CURL_LOG"
make_fixture linux amd64 v0.1.0-alpha.1
run --version v0.1.0-alpha.1 --bin-dir "$bin" || fail 'explicit prerelease installation'
cmp "$test_dir/archive/rustrush" "$bin/rustrush" || fail 'prerelease content differs'
if grep -F 'api.github.com' "$CURL_LOG" >/dev/null; then fail 'prerelease queried latest API'; fi
make_fixture linux amd64
run || fail 'latest installation using default directory'
cmp "$test_dir/archive/rustrush" "$HOME/.local/bin/rustrush" || fail 'default installation differs'
grep -F 'api.github.com/repos/TejasMehra/RustRush/releases/latest' "$CURL_LOG" >/dev/null ||
    fail 'latest API was not queried'
printf '{"name":"release","tag_name":"v1.2.3"}\n' > "$FIXTURES/release.json"
run --bin-dir "$bin" || fail 'latest installation from compact API response'
printf '%s *%s\n' "$hash" "$archive" > "$FIXTURES/SHA256SUMS"
run --version v1.2.3 --bin-dir "$bin" || fail 'binary-mode checksum entry'
mkdir -p "$test_dir/directory-destination/rustrush"
expect_failure 'destination is a directory' --version v1.2.3 --bin-dir "$test_dir/directory-destination"
[ -z "$(ls -A "$test_dir/directory-destination/rustrush")" ] || fail 'installed into destination directory'

printf 'original\n' > "$bin/rustrush"
printf '%064d  %s\n' 0 "$archive" > "$FIXTURES/SHA256SUMS"
expect_failure 'checksum verification failed' --version v1.2.3 --bin-dir "$bin"
[ "$(cat "$bin/rustrush")" = original ] || fail 'checksum failure replaced existing binary'
expect_failure 'checksum verification failed' --version v1.2.3 --bin-dir "$test_dir/not-created"
[ ! -e "$test_dir/not-created" ] || fail 'checksum failure created destination'

printf '%s  %s.extra\n' "$hash" "$archive" > "$FIXTURES/SHA256SUMS"
expect_failure 'missing or ambiguous checksum' --version v1.2.3 --bin-dir "$bin"
printf '%s  %s\n%s  %s\n' "$hash" "$archive" "$hash" "$archive" > "$FIXTURES/SHA256SUMS"
expect_failure 'missing or ambiguous checksum' --version v1.2.3 --bin-dir "$bin"

make_fixture linux amd64
rm "$FIXTURES/$archive"
expect_failure 'download failed' --version v1.2.3 --bin-dir "$bin"
[ "$(cat "$bin/rustrush")" = original ] || fail 'download failure replaced existing binary'

make_fixture linux amd64
tar -czf "$FIXTURES/$archive" -C "$test_dir/archive" rustrush rustrush
hash=$(checksum "$FIXTURES/$archive")
printf '%s  %s\n' "$hash" "$archive" > "$FIXTURES/SHA256SUMS"
expect_failure 'exactly one root rustrush member' --version v1.2.3 --bin-dir "$bin"
[ "$(cat "$bin/rustrush")" = original ] || fail 'invalid archive replaced existing binary'

MOCK_OS=Windows
export MOCK_OS
expect_failure 'unsupported operating system' --version v1.2.3 --bin-dir "$bin"
MOCK_OS=Linux MOCK_ARCH=mips
export MOCK_OS MOCK_ARCH
expect_failure 'unsupported architecture' --version v1.2.3 --bin-dir "$bin"
FAIL_UNAME=1
export FAIL_UNAME
expect_failure 'could not determine operating system' --version v1.2.3 --bin-dir "$bin"
unset FAIL_UNAME
MOCK_ARCH=x86_64
export MOCK_ARCH
expect_failure 'requires a value' --version
: > "$CURL_LOG"
expect_failure 'invalid release version' --version '../v1.2.3' --bin-dir "$bin"
expect_failure 'invalid release version' --version 'v1;touch injected' --bin-dir "$bin"
expect_failure 'invalid release version' --version 'v1$(touch injected)' --bin-dir "$bin"
[ ! -s "$CURL_LOG" ] || fail 'invalid version caused a download'
printf '{\n  "tag_name": "../v1.2.3"\n}\n' > "$FIXTURES/release.json"
expect_failure 'invalid release version' --bin-dir "$bin"
printf '{\n  "name": "no tag"\n}\n' > "$FIXTURES/release.json"
expect_failure 'invalid release version' --bin-dir "$bin"
[ "$(cat "$bin/rustrush")" = original ] || fail 'failure replaced existing binary'
[ -z "$(ls -A "$TMPDIR")" ] || fail 'temporary files were not cleaned up'
if [ -n "${RUSTRUSH_TEST_RELEASE_DIR:-}" ]; then
    [ -n "${RUSTRUSH_TEST_RELEASE_VERSION:-}" ] || fail 'release fixture version is required'
    MOCK_OS=Linux MOCK_ARCH=x86_64
    export MOCK_OS MOCK_ARCH
    release_archive="rustrush_${RUSTRUSH_TEST_RELEASE_VERSION}_linux_amd64.tar.gz"
    cp "$RUSTRUSH_TEST_RELEASE_DIR/$release_archive" "$FIXTURES/$release_archive"
    cp "$RUSTRUSH_TEST_RELEASE_DIR/SHA256SUMS" "$FIXTURES/SHA256SUMS"
    run --version "$RUSTRUSH_TEST_RELEASE_VERSION" --bin-dir "$bin" || fail 'installation of built release fixture'
    tar -xOzf "$FIXTURES/$release_archive" rustrush > "$test_dir/release-binary"
    cmp "$test_dir/release-binary" "$bin/rustrush" || fail 'release fixture installation differs'
fi
run --help || fail 'help failed'
grep -F -- '--version VERSION' "$output" >/dev/null || fail 'help is incomplete'
printf 'Installer tests passed.\n'
