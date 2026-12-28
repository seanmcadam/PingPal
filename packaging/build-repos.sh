#!/usr/bin/env bash
# Build and GPG-sign static APT and RPM repositories for GitHub Pages.
# Older packages already present under --repo-dir are preserved.
set -euo pipefail

usage() {
	cat <<'EOF'
Usage: packaging/build-repos.sh --repo-dir DIR --dist-dir DIR --gpg-key KEY

  --repo-dir DIR   gh-pages tree root (created if missing; older packages kept)
  --dist-dir DIR   directory of newly built *.deb and *.rpm files
  --gpg-key KEY    GPG key id or fingerprint already imported into GNUPGHOME

Optional environment:
  GPG_PASSPHRASE   if set, unlock the signing key via pinentry loopback
  GNUPGHOME        GnuPG home that already contains the signing key
EOF
}

REPO_DIR=""
DIST_DIR=""
GPG_KEY=""

while [ $# -gt 0 ]; do
	case "$1" in
		--repo-dir)
			REPO_DIR="${2:-}"
			shift 2
			;;
		--dist-dir)
			DIST_DIR="${2:-}"
			shift 2
			;;
		--gpg-key)
			GPG_KEY="${2:-}"
			shift 2
			;;
		-h|--help)
			usage
			exit 0
			;;
		*)
			echo "unknown argument: $1" >&2
			usage >&2
			exit 1
			;;
	esac
done

if [ -z "$REPO_DIR" ] || [ -z "$DIST_DIR" ] || [ -z "$GPG_KEY" ]; then
	usage >&2
	exit 1
fi

if [ ! -d "$DIST_DIR" ]; then
	echo "dist dir does not exist: $DIST_DIR" >&2
	exit 1
fi

need_cmd() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "required command not found: $1" >&2
		exit 1
	fi
}

need_cmd gpg
need_cmd dpkg-scanpackages
need_cmd apt-ftparchive
need_cmd createrepo_c
need_cmd gzip

gpg_sign() {
	if [ -n "${GPG_PASSPHRASE:-}" ]; then
		printf '%s\n' "$GPG_PASSPHRASE" | gpg --batch --yes --pinentry-mode loopback --passphrase-fd 0 --local-user "$GPG_KEY" "$@"
	else
		gpg --batch --yes --local-user "$GPG_KEY" "$@"
	fi
}

abs_dir() {
	mkdir -p "$1"
	(cd "$1" && pwd)
}

REPO_DIR="$(abs_dir "$REPO_DIR")"
DIST_DIR="$(cd "$DIST_DIR" && pwd)"

mkdir -p \
	"$REPO_DIR/apt/pool/main/p/pingpal" \
	"$REPO_DIR/apt/dists/stable/main/binary-amd64" \
	"$REPO_DIR/apt/dists/stable/main/binary-arm64" \
	"$REPO_DIR/rpm/x86_64" \
	"$REPO_DIR/rpm/aarch64"

copied_deb=0
for deb in "$DIST_DIR"/*.deb; do
	[ -e "$deb" ] || continue
	cp -f "$deb" "$REPO_DIR/apt/pool/main/p/pingpal/"
	copied_deb=1
done

copied_rpm=0
for rpm in "$DIST_DIR"/*x86_64.rpm; do
	[ -e "$rpm" ] || continue
	cp -f "$rpm" "$REPO_DIR/rpm/x86_64/"
	copied_rpm=1
done
for rpm in "$DIST_DIR"/*aarch64.rpm; do
	[ -e "$rpm" ] || continue
	cp -f "$rpm" "$REPO_DIR/rpm/aarch64/"
	copied_rpm=1
done

if [ "$copied_deb" -eq 0 ] && [ "$copied_rpm" -eq 0 ]; then
	echo "no .deb or .rpm packages found in $DIST_DIR" >&2
	exit 1
fi

gpg --batch --yes --export "$GPG_KEY" >"$REPO_DIR/pingpal.gpg"
gpg --batch --yes --armor --export "$GPG_KEY" >"$REPO_DIR/pingpal.asc"

if [ ! -s "$REPO_DIR/pingpal.gpg" ] || [ ! -s "$REPO_DIR/pingpal.asc" ]; then
	echo "failed to export public key $GPG_KEY" >&2
	exit 1
fi

sign_rpm_packages() {
	local arch_dir="$1"
	local rpm
	local gpg_bin
	local extra_args
	local passfile=""

	gpg_bin="$(command -v gpg)"
	extra_args="--batch --yes --no-tty"
	if [ -n "${GNUPGHOME:-}" ]; then
		extra_args="$extra_args --homedir $GNUPGHOME"
	fi
	if [ -n "${GPG_PASSPHRASE:-}" ]; then
		passfile="$(mktemp)"
		chmod 600 "$passfile"
		printf '%s\n' "$GPG_PASSPHRASE" >"$passfile"
		extra_args="$extra_args --pinentry-mode loopback --passphrase-file $passfile"
	fi

	for rpm in "$arch_dir"/*.rpm; do
		[ -e "$rpm" ] || continue
		if ! rpmsign --addsign \
			--define "_gpg_name $GPG_KEY" \
			--define "__gpg $gpg_bin" \
			--define "_gpg_sign_cmd_extra_args $extra_args" \
			"$rpm"; then
			rm -f "$passfile"
			return 1
		fi
	done

	if [ -n "$passfile" ]; then
		rm -f "$passfile"
	fi
}

if command -v rpmsign >/dev/null 2>&1; then
	sign_rpm_packages "$REPO_DIR/rpm/x86_64"
	sign_rpm_packages "$REPO_DIR/rpm/aarch64"
fi

(
	cd "$REPO_DIR/apt"
	for arch in amd64 arm64; do
		packages="dists/stable/main/binary-${arch}/Packages"
		dpkg-scanpackages --multiversion --arch "$arch" pool >"$packages"
		gzip -9nc "$packages" >"${packages}.gz"
	done

	# Drop previous Release metadata so a repeat publish cannot hash stale
	# signature files into the new Release. Write the temp file outside
	# dists/stable so the temp file itself is never hashed either.
	rm -f dists/stable/Release dists/stable/InRelease dists/stable/Release.gpg
	release_tmp="$(mktemp)"
	apt-ftparchive \
		-o APT::FTPArchive::Release::Origin=PingPal \
		-o APT::FTPArchive::Release::Label=PingPal \
		-o APT::FTPArchive::Release::Suite=stable \
		-o APT::FTPArchive::Release::Codename=stable \
		-o APT::FTPArchive::Release::Architectures="amd64 arm64" \
		-o APT::FTPArchive::Release::Components=main \
		release dists/stable >"$release_tmp"
	mv -f "$release_tmp" dists/stable/Release
)

gpg_sign --clearsign --output "$REPO_DIR/apt/dists/stable/InRelease" "$REPO_DIR/apt/dists/stable/Release"
gpg_sign --detach-sign --armor --output "$REPO_DIR/apt/dists/stable/Release.gpg" "$REPO_DIR/apt/dists/stable/Release"

for arch in x86_64 aarch64; do
	createrepo_c --update "$REPO_DIR/rpm/$arch"
	gpg_sign --detach-sign --armor \
		--output "$REPO_DIR/rpm/$arch/repodata/repomd.xml.asc" \
		"$REPO_DIR/rpm/$arch/repodata/repomd.xml"
done

cat >"$REPO_DIR/index.html" <<'EOF'
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>PingPal packages</title>
</head>
<body>
  <h1>PingPal packages</h1>
  <p>Signed APT and RPM repositories for PingPal.</p>
  <ul>
    <li>APT: <code>/apt</code> (suite <code>stable</code>, component <code>main</code>)</li>
    <li>RPM: <code>/rpm/x86_64</code> and <code>/rpm/aarch64</code></li>
    <li>APT keyring: <a href="pingpal.gpg"><code>pingpal.gpg</code></a></li>
    <li>RPM public key: <a href="pingpal.asc"><code>pingpal.asc</code></a></li>
  </ul>
</body>
</html>
EOF

: >"$REPO_DIR/.nojekyll"

echo "Updated APT and RPM repositories in $REPO_DIR"
