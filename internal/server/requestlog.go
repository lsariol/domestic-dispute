package server

import (
	"fmt"
	"net/http"

	"github.com/lsariol/blackboxlog"
)

// Requests is what the request log trusts about who sent a request.
type Requests struct {
	TrustedProxies []string // HTTP_TRUSTED_PROXIES: the ingress whose Cloudflare headers are believed, such as cloudflared
	DirectClients  bool     // HTTP_DIRECT_CLIENTS: a peer that isn't a trusted proxy is the visitor itself
	Monitors       []string // HTTP_MONITORS: uptime checkers' verified addresses, whose successful requests aren't logged
	Hosts          []string // HTTP_HOSTS: the host names logged, such as dispute.mobasity.com
}

// routeWords are the fixed path segments of the routes; any other segment, such as a pairing code, is logged as {id}.
var routeWords = map[string]bool{
	"r": true, "remote": true, "api": true, "sessions": true, "pair": true, "check": true, "qr": true, "ws": true, "healthz": true,
}

// logRequests logs each request once, when it completes, as an http request event; a WebSocket is logged when it closes.
func (s *Server) logRequests(next http.Handler, o Requests) (http.Handler, error) {
	opts := blackboxlog.HTTPOptions{
		TrustedProxies: o.TrustedProxies,
		DirectClients:  o.DirectClients,
		Hosts:          o.Hosts,
		SkipPaths:      []string{"/healthz", "/static/"},
		Route:          func(r *http.Request) string { return r.Pattern },
		PrivateSegment: func(seg string) bool { return !routeWords[seg] },
	}
	if len(o.Monitors) > 0 {
		// Sonar's outside checks, matched by the address Cloudflare sees as well as their User-Agent.
		opts.Monitors = o.Monitors
		opts.MonitorUserAgents = []string{"Sonar/"}
	}
	h, err := blackboxlog.HTTPMiddleware(s.log, next, opts)
	if err == nil {
		return h, nil
	}
	// Name the setting at fault, trying each list on its own when the rest is fine.
	if _, baseErr := blackboxlog.HTTPMiddleware(s.log, next, blackboxlog.HTTPOptions{}); baseErr == nil {
		for _, c := range []struct {
			setting string
			opts    blackboxlog.HTTPOptions
		}{
			{"HTTP_TRUSTED_PROXIES", blackboxlog.HTTPOptions{TrustedProxies: opts.TrustedProxies}},
			{"HTTP_MONITORS", blackboxlog.HTTPOptions{Monitors: opts.Monitors}},
			{"HTTP_HOSTS", blackboxlog.HTTPOptions{Hosts: opts.Hosts}},
		} {
			if _, settingErr := blackboxlog.HTTPMiddleware(s.log, next, c.opts); settingErr != nil {
				return nil, fmt.Errorf("config: %s: %w; fix it in the environment", c.setting, settingErr)
			}
		}
	}
	return nil, fmt.Errorf("server: request log: %w", err)
}
