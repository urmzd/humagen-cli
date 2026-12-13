package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	humagenapi "github.com/urmzd/humagen/pkg/client"
)

// minServerVersion is the oldest Humagen server this humagen works with: the
// first release that serves the API under /api/v1.
const minServerVersion = "v0.293.0"

// apiProbeTimeout bounds the API v1 check, as the client bounds its
// readiness probe, so a server that does not answer stalls no command for
// the API timeout.
var apiProbeTimeout = 4 * time.Second

// apiV1Servers holds the addresses that passed requireAPIv1 in this process.
// A refusal is not kept, because the server can be upgraded while the
// terminal runs.
var apiV1Servers sync.Map

// requireAPIv1 refuses a server that does not serve API v1. It reads the
// caller with the selected client, which sends the context's token to the
// server's own address and follows no redirect, so it sees past a proxy in
// front of the server as the calls that follow do. A v1 server answers the
// caller, 401 or 403; an older server answers 404. Only a 2xx or a 403 is
// kept as a pass: the client reports 401 and a sign-in redirect as one
// error, and a redirect proves nothing. Any other answer passes uncached, so
// the call that follows reports it.
func requireAPIv1(ctx context.Context, sel selection) error {
	if _, ok := apiV1Servers.Load(sel.target.URL); ok {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, apiProbeTimeout)
	defer cancel()
	_, err := sel.client.Me(probeCtx)
	var status *humagenapi.StatusError
	answered := errors.As(err, &status)
	switch {
	case err == nil || (answered && status.Code == http.StatusForbidden):
		apiV1Servers.Store(sel.target.URL, true)
	case answered && status.Code == http.StatusNotFound && (status.Problem == "" || status.Problem == "no_such_route"):
		return noAPIv1(sel)
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		return fmt.Errorf("%s did not answer within %s when asked for API v1; check that the server is running, then try again", sel.label(), apiProbeTimeout)
	}
	return nil
}

// noAPIv1 tells a person how to reach a server that does not serve API v1:
// update the local one, or ask the admin of a hosted one to upgrade it. A
// hosted context that sent no token may have met a front door that hides
// the API from callers without one, so the message names that cause too.
func noAPIv1(sel selection) error {
	if sel.name == "local" {
		return fmt.Errorf("the local server at %s does not serve API v1 (Humagen server %s or newer), which this humagen needs; run humagen update, then humagen server stop, or upgrade and restart the server you run at %s", sel.target.URL, minServerVersion, sel.target.URL)
	}
	hint := ""
	switch {
	case sel.tokenUnset():
		hint = fmt.Sprintf(" (or set %s: the server may need a token)", sel.target.TokenEnv)
	case sel.target.TokenEnv == "":
		hint = " (or save the context with --token-env: the server may need a token)"
	}
	return fmt.Errorf("%s does not serve API v1 (Humagen server %s or newer), which this humagen needs; ask its admin to upgrade it%s", sel.label(), minServerVersion, hint)
}
