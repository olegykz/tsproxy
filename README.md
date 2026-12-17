# tsproxy

A Tailscale node with a **password-protected SOCKS5 proxy**, for hosts where you don't have root and
`127.0.0.1` is shared with other users (a shared seedbox, for example).

`tailscaled --socks5-server` has no authentication. On a shared host, every other account can connect to
that port and use your tailnet and your exit node. tsproxy runs the node in-process with
[tsnet](https://tailscale.com/kb/1244/tsnet) and serves SOCKS5 with username/password
(Tailscale's own `net/socks5` package), so no unauthenticated port is left open.

Optionally, it also forwards HTTP to a service on your tailnet (for example FlareSolverr at home),
but only for requests under a secret path: `http://127.0.0.1:18191/<fs_token>/...`. Anything else gets 404.

## Build

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o tsproxy .
```

## Run

Create the secrets file (mode 0600; tsproxy refuses to start if group/others can read it):

```bash
bash gen-secrets.sh    # writes ~/tsproxy/secrets with random socks_user, socks_pass, fs_token
```

```bash
./tsproxy -dir ~/tailscale -secrets ~/tsproxy/secrets -exit-node 100.x.y.z \
  -fs-target http://100.x.y.z:8191
```

On first start the log prints a Tailscale login URL. After logging in, allow the node to use your exit node
in the admin console. State is kept in `<dir>/tailscaled.state` (same format as `tailscaled --state`,
so an existing node's state can be reused).

| Flag | Default | |
|---|---|---|
| `-dir` | required | state directory |
| `-secrets` | required | secrets file: `socks_user`, `socks_pass`, and `fs_token` when `-fs-target` is set (each at least 8 characters) |
| `-exit-node` | none | Tailscale IP of the exit node for SOCKS traffic |
| `-hostname` | `tsproxy` | node name in the tailnet |
| `-socks-listen` | `127.0.0.1:1055` | SOCKS5 address |
| `-fs-target` | off | URL of the HTTP service on the tailnet |
| `-fs-listen` | `127.0.0.1:18191` | address of the token-path HTTP proxy |

Use it from a client: `curl -x socks5h://USER:PASS@127.0.0.1:1055 https://api.ipify.org`.

Both ports are bound before the node comes up, so a second copy (from a cron watchdog, say) exits
immediately instead of starting another instance on the same node key. A watchdog line:

```
*/5 * * * * pgrep -u $USER -x tsproxy >/dev/null || (cd $HOME/tsproxy && nohup ./tsproxy -dir $HOME/tailscale -secrets $HOME/tsproxy/secrets -exit-node 100.x.y.z >> tsproxy.log 2>&1 &)
```

## Background

Written to run [rutracker-cf-proxy](https://github.com/rofl3228/rutracker-cf-proxy) for Prowlarr on a shared
seedbox, with Cloudflare solved from a home IP. Nothing in it is specific to that.

## License

MIT
