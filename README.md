# PingPal

Curses-based ICMP monitor for multiple IPv4 hosts. Each target is probed on an interval and shown as one row of latest latency, windowed average latency, and windowed packet loss.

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
| `-version` | | Print the version and exit |

`-d`, `-l`, `-c`, and `-p` must be greater than 0.

## ICMP privileges

PingPal first opens an unprivileged datagram ICMP socket (`udp4`). That succeeds when the process group ID is inside `net.ipv4.ping_group_range`. If `udp4` fails, it falls back to a raw `ip4:icmp` socket, which requires root or `CAP_NET_RAW`.

## Display

Rows are sorted by target name. Until the first probe is recorded, a row is the target name only. After that:

```
<target> Latency: <latest> Avg Latency: <avg> Loss: <pct>%
```

- `Latency` is the latest successful RTT in milliseconds. If the latest probe timed out or was dropped, the field is `timeout`. Other probe errors are shown truncated.
- `Avg Latency` is the mean RTT of successful replies in the `-p` window, or `n/a` when none succeeded.
- `Loss` is the percentage of probes in the window that were dropped.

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
