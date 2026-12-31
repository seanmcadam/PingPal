# PingPal

Curses-based ICMP monitor for multiple IPv4 hosts. Each target is probed on an interval and shown as one row of latest latency, windowed average latency, windowed packet loss, and a latency sparkline.

## Build

PingPal is a pure-Go program. Static Linux binaries are built with CGO disabled.

Requires:

- Go (version in `go.mod`)

```
CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=v0.1.0" -o pingpal .
```

Unstamped builds report `dev`, or the module version when installed with `go install`. To embed a git tag:

```
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(git describe --tags --always --dirty)" -o pingpal .
```

## Packages

`.deb` and `.rpm` packages are built with [nfpm](https://nfpm.goreleaser.com/) from `packaging/nfpm.yaml`. Each package installs a static `/usr/bin/pingpal` binary. The postinstall script applies `cap_net_raw+ep` when `setcap` is available so the process can fall back to a raw ICMP socket without running as root.

```
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=v0.1.0" -o dist/pingpal-amd64 .
ARCH=amd64 VERSION=v0.1.0 nfpm package -f packaging/nfpm.yaml -p deb -t dist/
ARCH=amd64 VERSION=v0.1.0 nfpm package -f packaging/nfpm.yaml -p rpm -t dist/
```

Offline or artifact installs can use the downloaded `.deb` directly:

```
sudo apt install ./pingpal_<ver>-1_amd64.deb
```

## Install on Ubuntu / Linux Mint (APT — automatic updates)

Add the signed GitHub Pages APT repository once. After that, `apt upgrade` and Mint's Update Manager pick up new PingPal releases automatically.

```
curl -fsSL https://seanmcadam.github.io/PingPal/pingpal.gpg | sudo tee /usr/share/keyrings/pingpal.gpg > /dev/null
sudo tee /etc/apt/sources.list.d/pingpal.sources > /dev/null <<'EOF'
Types: deb
URIs: https://seanmcadam.github.io/PingPal/apt
Suites: stable
Components: main
Signed-By: /usr/share/keyrings/pingpal.gpg
EOF
sudo apt update && sudo apt install pingpal
```

## Install on Fedora / RHEL (DNF — automatic updates)

```
sudo tee /etc/yum.repos.d/pingpal.repo > /dev/null <<'EOF'
[pingpal]
name=PingPal
baseurl=https://seanmcadam.github.io/PingPal/rpm/$basearch/
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=https://seanmcadam.github.io/PingPal/pingpal.asc
EOF
sudo dnf install pingpal
```

`dnf upgrade` then installs later PingPal releases from the same repository.

## Maintainer: one-time APT/RPM repo setup

1. Generate a dedicated GPG signing key and export the armored private key:

```
gpg --quick-generate-key "PingPal APT/RPM signing key" rsa4096 sign never
gpg --armor --export-secret-keys "PingPal APT/RPM signing key"
```

2. Add `GPG_PRIVATE_KEY` (and `GPG_PASSPHRASE` if the key is passphrase-protected) in GitHub repo Settings -> Secrets and variables -> Actions.

3. Enable GitHub Pages in Settings -> Pages (Deploy from branch `gh-pages` / `/ (root)`).

4. Run the `Package` workflow manually with `version: v0.1.0` and `publish: true`, or push the next `v*` tag.

The publish job runs `packaging/build-repos.sh` and updates the `gh-pages` branch. It does not create a GitHub Release.

## Run

```
./pingpal [flags] host [host ...]
./pingpal -a 1.1.1.1 -a 8.8.8.8
./pingpal -d 1 -l 5 -c 2 -p 300 1.1.1.1 example.com
```

Targets are IPv4 addresses or hostnames resolved as IPv4. At least one target is required. `-a` is repeatable and may be combined with positional hosts. `-h` / `--help` prints flag usage, including the version, and exits 0. `-version` prints the version and exits 0.

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-a` | | Target host (repeatable) |
| `-d` | `1` | Display refresh interval in seconds |
| `-l` | `5` | Probe interval in seconds |
| `-c` | `2` | ICMP reply timeout in seconds |
| `-p` | `300` | Averaging window for latency and loss, in seconds |
| `-window` | `2m` | Sparkline window as a duration (`2m`, `30s`, …) |
| `-threshold` | `100ms` | Latency color threshold as a duration |
| `-ascii` | | Use ASCII sparkline characters instead of UTF-8 blocks |
| `-version` | | Print the version and exit |

`-d`, `-l`, `-c`, and `-p` must be greater than 0. `-window` must be greater than 0 and at least as long as `-l`. `-threshold` must be greater than 0. The sparkline ring keeps at least `window / interval` samples per host (at least 1). When the terminal is wide enough that the chart has more columns than that, the ring grows to the current chart width and keeps existing samples. Narrowing the terminal does not shrink the ring.

## ICMP privileges

PingPal first opens an unprivileged datagram ICMP socket (`udp4`). That succeeds when the process group ID is inside `net.ipv4.ping_group_range`. If `udp4` fails, it falls back to a raw `ip4:icmp` socket, which requires root or `CAP_NET_RAW`.

## Display

Rows are sorted by target name. Until the first probe is recorded, a row is the target name only. After that:

```
<target> L: <latest> AvL: <avg> Loss: <pct>% <sparkline>
```

- The target column is padded to the longest host name or IP in the frame. `L`, `AvL`, and `Loss` values are fixed-width and right-aligned so the columns line up. Widths are measured in runes.
- `L` is the latest successful RTT in milliseconds, rounded to one decimal place (for example `12.3 ms`). If the latest probe timed out or was dropped, the field is `timeout`. Other probe errors are shown truncated.
- `AvL` is the mean RTT of successful replies in the `-p` window, shown with the same one-decimal millisecond format, or `n/a` when none succeeded.
- `Loss` is the percentage of probes in the window that were dropped, rounded to one decimal place (for example `33.3%`).
- The sparkline uses every remaining column on the row, newest on the right. When there are fewer samples than columns, the left side is blank. Default levels `▁▂▃▄▅▆▇█` run from low to high RTT, auto-scaled to the max successful RTT for that host. `×` is a dropped probe. Unfilled slots are spaces. `-ascii` restores `_.-=^#` and `X`.
- Color is used only when stdout is a terminal, `TERM` is set and not `dumb`, and `NO_COLOR` is unset. Drops, including `L: timeout`, are red. Successful replies above `-threshold` are yellow. Replies at or below the threshold use the default terminal color. Escape sequences do not count toward row width.

Example (`-window 10s -l 1`):

```
1.1.1.1   L: 12.0 ms AvL: 11.5 ms Loss:   0.0% ▁▂▃▄▅▆▇█
192.0.2.1 L: timeout AvL:     n/a Loss: 100.0% ××××××××
```

## Keys and signals

- `q` / `Q` exits
- `Ctrl-C` exits
- `SIGINT` / `SIGTERM` exit
- Terminal resize redraws the screen

## Versioning

PingPal uses Semantic Versioning. Release tags are `vMAJOR.MINOR.PATCH`, with optional prereleases such as `v0.1.0-rc.1`. Versioning starts at `v0.1.0`.

Versions are cut with annotated git tags:

```
git tag -a v0.1.0 -m "v0.1.0"
```

Release builds embed that tag with `-ldflags "-X main.version=v0.1.0"`. `pingpal -version` and `pingpal -h` print the embedded version.

## License

PingPal is licensed under the GNU General Public License v2.0 only (`GPL-2.0-only`). See [LICENSE](LICENSE).
