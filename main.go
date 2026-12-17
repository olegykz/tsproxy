// tsproxy: a Tailscale node (tsnet) with a password-protected SOCKS5 proxy, for hosts where
// 127.0.0.1 is shared with other users (e.g. a shared seedbox) and `tailscaled --socks5-server`,
// which has no authentication, would let anyone use your tailnet and exit node.
//
//   - SOCKS5 on -socks-listen, with username/password. Internet traffic leaves through -exit-node.
//   - Optional HTTP reverse proxy on -fs-listen to -fs-target (a service on the tailnet, e.g. FlareSolverr),
//     only for paths starting with /<fs_token>/ (the prefix is stripped before forwarding).
//
// State lives in <dir>/tailscaled.state, the same format as `tailscaled --state`, so an existing
// node can be reused. Secrets file (mode 0600), one key=value per line: socks_user, socks_pass,
// and fs_token when -fs-target is set.
package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"flag"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/net/socks5"
	"tailscale.com/tsnet"
)

func readSecrets(path string, keys []string) map[string]string {
	fi, err := os.Stat(path)
	if err != nil {
		log.Fatalf("secrets: %v", err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		log.Fatalf("secrets: %s must not be readable by group/others (chmod 600)", path)
	}
	f, err := os.Open(path)
	if err != nil {
		log.Fatalf("secrets: %v", err)
	}
	defer f.Close()
	m := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	for _, k := range keys {
		if len(m[k]) < 8 {
			log.Fatalf("secrets: %s missing or shorter than 8 chars", k)
		}
	}
	return m
}

func main() {
	dir := flag.String("dir", "", "state dir containing tailscaled.state")
	hostname := flag.String("hostname", "tsproxy", "tailscale hostname")
	exitNode := flag.String("exit-node", "", "exit node tailscale IP")
	secretsPath := flag.String("secrets", "", "secrets file")
	socksListen := flag.String("socks-listen", "127.0.0.1:1055", "SOCKS5 listen address")
	fsListen := flag.String("fs-listen", "127.0.0.1:18191", "listen address of the token-path HTTP proxy (used with -fs-target)")
	fsTarget := flag.String("fs-target", "", "URL of the HTTP service on the tailnet, e.g. http://100.x.y.z:8191 (empty = off)")
	flag.Parse()
	if *dir == "" || *secretsPath == "" {
		log.Fatal("-dir and -secrets are required")
	}
	keys := []string{"socks_user", "socks_pass"}
	if *fsTarget == "" {
		*fsListen = ""
	} else {
		keys = append(keys, "fs_token")
	}
	sec := readSecrets(*secretsPath, keys)

	// Bind the ports before bringing the node up: a second copy (e.g. a watchdog race) must exit here,
	// without starting another tsnet instance on the same state and node key.
	socksLn, err := net.Listen("tcp", *socksListen)
	if err != nil {
		log.Fatalf("socks listen: %v", err)
	}
	var fsLn net.Listener
	if *fsListen != "" {
		if fsLn, err = net.Listen("tcp", *fsListen); err != nil {
			log.Fatalf("fs listen: %v", err)
		}
	}

	s := &tsnet.Server{
		Dir:      *dir,
		Hostname: *hostname,
		Logf:     func(string, ...any) {}, // backend logs are very chatty
		UserLogf: log.Printf,
	}
	ctx := context.Background()
	if _, err := s.Up(ctx); err != nil {
		log.Fatalf("tsnet up: %v", err)
	}
	if *exitNode != "" {
		lc, err := s.LocalClient()
		if err != nil {
			log.Fatalf("local client: %v", err)
		}
		ip, err := netip.ParseAddr(*exitNode)
		if err != nil {
			log.Fatalf("exit node: %v", err)
		}
		if _, err := lc.EditPrefs(ctx, &ipn.MaskedPrefs{Prefs: ipn.Prefs{ExitNodeIP: ip}, ExitNodeIPSet: true}); err != nil {
			log.Fatalf("set exit node: %v", err)
		}
		log.Printf("exit node set to %s", ip)
	}

	socksSrv := &socks5.Server{
		Logf:     func(string, ...any) {},
		Dialer:   s.Dial,
		Username: sec["socks_user"],
		Password: sec["socks_pass"],
	}
	go func() { log.Fatalf("socks: %v", socksSrv.Serve(socksLn)) }()
	log.Printf("SOCKS5 (auth required) on %s", *socksListen)

	if fsLn != nil {
		target, err := url.Parse(*fsTarget)
		if err != nil {
			log.Fatalf("fs-target: %v", err)
		}
		prefix := "/" + sec["fs_token"]
		rp := httputil.NewSingleHostReverseProxy(target)
		rp.Transport = &http.Transport{DialContext: s.Dial, ResponseHeaderTimeout: 10 * time.Minute}
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			if len(p) < len(prefix) || subtle.ConstantTimeCompare([]byte(p[:len(prefix)]), []byte(prefix)) != 1 ||
				(len(p) > len(prefix) && p[len(prefix)] != '/') {
				http.NotFound(w, r)
				return
			}
			r.URL.Path = p[len(prefix):]
			if r.URL.Path == "" {
				r.URL.Path = "/"
			}
			r.URL.RawPath = ""
			rp.ServeHTTP(w, r)
		})
		go func() { log.Fatalf("fs proxy: %v", http.Serve(fsLn, h)) }()
		log.Printf("HTTP proxy (token path) on %s -> %s", *fsListen, *fsTarget)
	}
	select {}
}
