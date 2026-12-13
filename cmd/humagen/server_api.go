package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	humagenapi "github.com/urmzd/humagen/pkg/client"
)

// minServerVersion is the oldest Humagen server this humagen works with: the
// first release that serves the API under /api/v1.
const minServerVersion = "v0.293.0"

// apiV1Servers holds the addresses that passed requireAPIv1 in this process.
// A refusal is not kept, because the server can be upgraded while the
// terminal runs.
var apiV1Servers sync.Map

// requireAPIv1 refuses a server that predates API v1. It reads the caller
// with no credential: a v1 server answers 401, or the caller when it asks for
// no sign-in, and an older server answers 404. Any other answer passes, so
// the call that follows reports it.
func requireAPIv1(ctx context.Context, sel selection) error {
	if _, ok := apiV1Servers.Load(sel.target.URL); ok {
		return nil
	}
	probe, err := humagenapi.New(sel.target.URL, "")
	if err != nil {
		return err
	}
	_, err = probe.Me(ctx)
	var status *humagenapi.StatusError
	answered := errors.As(err, &status)
	switch {
	case answered && status.Code == http.StatusNotFound && (status.Problem == "" || status.Problem == "no_such_route"):
		return serverTooOld(sel)
	case err == nil || answered || errors.Is(err, humagenapi.ErrSignInRequired):
		apiV1Servers.Store(sel.target.URL, true)
	}
	return nil
}

// serverTooOld tells a person how to reach a server that predates API v1:
// update the local one, or ask the admin of a hosted one to upgrade it.
func serverTooOld(sel selection) error {
	if sel.name == "local" {
		return fmt.Errorf("the local server at %s is older than Humagen server %s, which this humagen needs; run humagen update, then humagen server stop", sel.target.URL, minServerVersion)
	}
	return fmt.Errorf("%s runs a Humagen server older than %s, which this humagen needs; ask its admin to upgrade it", sel.label(), minServerVersion)
}
