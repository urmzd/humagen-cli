package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	humagenapi "github.com/urmzd/humagen/pkg/client"
	"golang.org/x/term"
)

func terminalFile(v any) bool { f, ok := v.(*os.File); return ok && term.IsTerminal(int(f.Fd())) }

// signInStatus is the status of a server that asks for browser sign-in first.
const signInStatus = "sign-in required"

func newServerCmd() *cobra.Command {
	root := &cobra.Command{Use: "server", Short: "Inspect the selected Humagen server", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	root.AddCommand(&cobra.Command{Use: "status", Short: "Show the server address, storage, and workspace", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return workspaceCommand(cmd, "status") }})
	root.AddCommand(&cobra.Command{Use: "stop", Short: "Stop the local server that humagen started", Args: cobra.NoArgs, RunE: stopLocalServer})
	return root
}

// stopLocalServer stops the local context's server when humagen started it.
func stopLocalServer(cmd *cobra.Command, _ []string) error {
	address := localAddress()
	client, err := humagenapi.New(address, "")
	if err != nil {
		return err
	}
	stopped, err := client.StopLocal(cmd.Context())
	if err != nil {
		return err
	}
	if stopped {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Stopped local · %s\n", address)
	} else {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No local server that humagen started is running at %s\n", address)
	}
	return nil
}

// localOnlyFlags names the explicitly set flags that only the commands that
// run agents on this machine read, so a bare humagen, which works on the
// server, can refuse them.
func localOnlyFlags(cmd *cobra.Command) []string {
	var names []string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		switch f.Name {
		case "format", "web", "continue", "resume", "agent", "context":
			return
		}
		names = append(names, "--"+f.Name)
	})
	return names
}

func newConfigureCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "configure", Short: "Open or update settings for the selected workspace", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return workspaceCommand(cmd, "configure") }}
	cmd.Flags().Bool("show", false, "Write the current settings as JSON")
	cmd.Flags().String("file", "", "Apply a complete workspace settings JSON document")
	cmd.Flags().Bool("no-browser", false, "Print the settings URL")
	cmd.MarkFlagsMutuallyExclusive("show", "file", "no-browser")
	return cmd
}

// selection is the selected context's server and what its readiness probe said.
type selection struct {
	client *humagenapi.Client
	name   string
	target serverTarget
	status humagenapi.Status
}

// label names the context and its address for messages.
func (s selection) label() string { return fmt.Sprintf("%s (%s)", s.name, s.target.URL) }

// tokenUnset reports a context that names a token variable which is unset or
// empty, so its authenticated calls go out without a token.
func (s selection) tokenUnset() bool {
	return s.target.TokenEnv != "" && os.Getenv(s.target.TokenEnv) == ""
}

// warnUnsetToken tells a command that makes authenticated calls that no
// token will be sent. Call it once per command.
func warnUnsetToken(cmd *cobra.Command, s selection) {
	if s.tokenUnset() {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s is not set, so no token is sent to %s\n", s.target.TokenEnv, s.name)
	}
}

// forbidden reports an authenticated call the server refused with 403. The
// client reports redirects and 401 as ErrSignInRequired, and keeps 403 a
// *StatusError because the caller may be signed in without the permission.
func forbidden(err error) bool {
	var status *humagenapi.StatusError
	return errors.As(err, &status) && status.Code == http.StatusForbidden
}

// authError explains an authenticated call that the server refused for want
// of sign-in or a token, naming an unset token variable.
func authError(s selection, err error) error {
	if err == nil || (!errors.Is(err, humagenapi.ErrSignInRequired) && !forbidden(err)) {
		return err
	}
	switch {
	case s.tokenUnset():
		return fmt.Errorf("%s asks for sign-in (%w); %s is not set, so no token was sent", s.label(), err, s.target.TokenEnv)
	case s.name == "local":
		return fmt.Errorf("%s asks for sign-in (%w); the local context sends no token, so select a context saved with --token-env", s.label(), err)
	case s.target.TokenEnv == "":
		return fmt.Errorf("%s asks for sign-in (%w); save the context with --token-env naming a variable that holds an API token", s.label(), err)
	}
	return fmt.Errorf("%s refused the token in %s (%w)", s.label(), s.target.TokenEnv, err)
}

// requireServing refuses a server that cannot take requests yet, or any more.
// A server behind browser sign-in passes: its sign-in belongs to the browser.
func requireServing(s selection) error {
	switch s.status.Status {
	case "ready", signInStatus:
		return nil
	case "starting":
		return fmt.Errorf("%s: server is starting; try again when humagen server status says ready", s.label())
	case "draining":
		return fmt.Errorf("%s: server is draining and takes no new work; try again once it has restarted", s.label())
	}
	return fmt.Errorf("%s: server is %s", s.label(), s.status.Status)
}

// serverError explains a failed readiness probe: a server that is not
// running or cannot be reached, or an address that something other than a
// Humagen server answers.
func serverError(name string, target serverTarget, err error) error {
	label := fmt.Sprintf("%s (%s)", name, target.URL)
	var op *net.OpError
	var ue *url.Error
	unreachable := (errors.As(err, &op) && op.Op == "dial") || (errors.As(err, &ue) && ue.Timeout())
	switch {
	case unreachable && name == "local":
		return fmt.Errorf("the local server is not running at %s; start it with humagen", target.URL)
	case unreachable:
		cause := err
		if op != nil && op.Err != nil {
			cause = op.Err
		}
		return fmt.Errorf("cannot reach %s at %s (%v)", name, target.URL, cause)
	case errors.Is(err, humagenapi.ErrNotHumagenServer) && name == "local":
		host := target.URL
		if u, perr := url.Parse(target.URL); perr == nil {
			host = u.Host
		}
		return fmt.Errorf("%s is taken by something that is not a Humagen server (%w); set HUMAGEN_LOCAL_URL to another loopback port, such as http://127.0.0.1:8090", host, err)
	case errors.Is(err, humagenapi.ErrNotHumagenServer):
		return fmt.Errorf("%s does not answer as a Humagen server (%w); check the address with humagen context list", label, err)
	}
	return fmt.Errorf("%s: %w", label, err)
}

func selectedServer(cmd *cobra.Command, autoStart bool) (selection, error) {
	dir, err := contextDirectory()
	if err != nil {
		return selection{}, err
	}
	cfg, err := readContexts(dir)
	if err != nil {
		return selection{}, err
	}
	name := cfg.Active
	if f := cmd.Flags().Lookup("context"); f != nil && f.Changed {
		name = f.Value.String()
	}
	return serverFor(cmd, cfg, name, autoStart, false)
}

// serverFor selects the context name of cfg, starting the local server when
// name is local and autoStart is set. quiet asks nothing and prints nothing,
// for a terminal that is already drawing.
func serverFor(cmd *cobra.Command, cfg contextConfig, name string, autoStart, quiet bool) (selection, error) {
	target, ok := cfg.Servers[name]
	if !ok {
		return selection{}, exitError{code: exitInvalid, err: fmt.Errorf("no context named %q; list them with humagen context list", name)}
	}
	var err error
	sel := selection{name: name, target: target}
	token := ""
	if sel.target.TokenEnv != "" {
		token = os.Getenv(sel.target.TokenEnv)
	}
	sel.client, err = humagenapi.New(sel.target.URL, token)
	if err != nil {
		return selection{}, err
	}
	if name == "local" && autoStart {
		interactive := !quiet && terminalFile(cmd.InOrStdin()) && terminalFile(cmd.OutOrStdout())
		installer := &updater{client: &http.Client{Timeout: 5 * time.Minute}, goos: runtime.GOOS, goarch: runtime.GOARCH, out: cmd.ErrOrStderr()}
		// Something already listening needs no humagenctl: a server in Docker
		// or under a development supervisor, or another service, which the
		// start below names.
		if !listening(sel.target.URL) {
			if err := ensureServerBinary(cmd.Context(), cmd.ErrOrStderr(), interactive, installer); err != nil {
				return selection{}, err
			}
		}
		logDir, derr := localLogDirectory()
		if derr != nil {
			return selection{}, derr
		}
		rotateLocalLog(logDir, sel.target.URL)
		// The server asks nothing: it takes its model keys and its database
		// from the environment, or reads the humagen.yaml that humagenctl
		// setup wrote. /config changes the rest.
		opts := humagenapi.LocalStart{Directory: logDir, Output: cmd.ErrOrStderr()}
		if quiet {
			opts.Output = io.Discard
		}
		sel.status, err = sel.client.EnsureLocal(cmd.Context(), opts)
	} else {
		sel.status, err = sel.client.Status(cmd.Context())
	}
	switch {
	case errors.Is(err, humagenapi.ErrSignInRequired):
		sel.status = humagenapi.Status{Status: signInStatus}
	case err != nil:
		return selection{}, serverError(sel.name, sel.target, err)
	}
	if err := requireAPIv1(cmd.Context(), sel); err != nil {
		return selection{}, err
	}
	return sel, nil
}

// localLogDirectory holds the log of the local server humagen starts: the
// user cache directory, which on Windows is LocalAppData.
func localLogDirectory() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "humagen-cli"), nil
}

// maxLocalLog is the size above which the local server's log is rotated
// before a start.
const maxLocalLog = 4 << 20

// rotateLocalLog keeps the local server's log bounded: when nothing listens
// on the address, so a start may follow and no server holds the log open, a
// log over maxLocalLog becomes server-PORT.log.1, replacing the previous one.
func rotateLocalLog(dir, address string) {
	u, err := url.Parse(address)
	if err != nil || u.Port() == "" {
		return
	}
	path := filepath.Join(dir, "server-"+u.Port()+".log")
	info, err := os.Stat(path)
	if err != nil || info.Size() <= maxLocalLog {
		return
	}
	if conn, err := net.DialTimeout("tcp", u.Host, 500*time.Millisecond); err == nil {
		_ = conn.Close()
		return
	}
	_ = os.Rename(path, path+".1")
}

func workspaceCommand(cmd *cobra.Command, action string) error {
	sel, err := selectedServer(cmd, action != "status")
	if err != nil {
		return err
	}
	if action == "status" {
		warnUnsetToken(cmd, sel)
		name, err := sel.client.Workspace(cmd.Context())
		if err != nil {
			return authError(sel, err)
		}
		if name == "" {
			name = "unavailable"
		}
		storage := sel.status.Storage
		if storage == "" {
			storage = "unreported"
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Context     %s\nAddress     %s\nStatus      %s\nStorage     %s\nWorkspace   %s\n", sel.name, sel.target.URL, sel.status.Status, storage, name)
		return nil
	}
	if err := requireServing(sel); err != nil {
		return err
	}
	if action == "configure" {
		show, _ := cmd.Flags().GetBool("show")
		file, _ := cmd.Flags().GetString("file")
		if show || file != "" {
			warnUnsetToken(cmd, sel)
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Configuring %s · %s\n", sel.name, sel.target.URL)
			var data json.RawMessage
			if show {
				data, err = sel.client.Settings(cmd.Context())
			} else {
				data, err = os.ReadFile(file)
				if err == nil {
					data, err = sel.client.ReplaceSettings(cmd.Context(), data)
				}
			}
			if err != nil {
				return authError(sel, err)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(data)
		}
	}
	configuring := action == "configure"
	address := sel.client.Console(configuring)
	label := "Workspace"
	if configuring {
		label = "Configuring"
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s %s · %s\n", label, sel.name, address)
	if sel.status.Status == signInStatus {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "This server asks for browser sign-in.")
	}
	if sel.status.Storage == "memory" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Storage is in memory. Runs and settings expire when the server stops.")
	}
	noBrowser, _ := cmd.Flags().GetBool("no-browser")
	if noBrowser || !terminalFile(cmd.OutOrStdout()) {
		return nil
	}
	// The server is up and its address is printed, so a browser that cannot
	// open (over SSH, or with no xdg-open) is only a warning.
	if err := openWorkspaceURL(address); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not open a browser (%v). Open the address above.\n", err)
	}
	return nil
}

// runSuite starts a saved suite on the selected server: refusing every set
// flag it does not read, then checking the server state before posting.
func runSuite(cmd *cobra.Command, suite string) error {
	var unread []string
	// cmd.Flags holds the local and the inherited flags with what was set;
	// LocalFlags copies them without recording which were.
	cmd.Flags().VisitAll(func(fl *pflag.Flag) {
		if fl.Changed && fl.Name != "format" {
			unread = append(unread, "--"+fl.Name)
		}
	})
	if len(unread) > 0 {
		return exitError{code: exitInvalid, err: fmt.Errorf("a server suite run takes the suite name and --format alone, not %s; select its server with humagen context use", strings.Join(unread, ", "))}
	}
	format, _ := cmd.Flags().GetString("format")
	if format != formatHuman && format != formatJSON {
		return exitError{code: exitInvalid, err: fmt.Errorf("a server suite run writes --format human or json, not %q", format)}
	}
	sel, err := selectedServer(cmd, true)
	if err != nil {
		return err
	}
	if err := requireServing(sel); err != nil {
		return err
	}
	warnUnsetToken(cmd, sel)
	if sel.status.Status == signInStatus && os.Getenv(sel.target.TokenEnv) == "" {
		return authError(sel, humagenapi.ErrSignInRequired)
	}
	data, err := sel.client.RunSuite(cmd.Context(), suite)
	if err != nil {
		return authError(sel, err)
	}
	if format == formatJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(data)
	}
	return printSuiteRun(cmd.OutOrStdout(), sel, suite, data)
}

// printSuiteRun summarizes a started suite run for a person.
func printSuiteRun(w io.Writer, sel selection, suite string, data json.RawMessage) error {
	var run struct {
		ID      string `json:"id"`
		Suite   string `json:"suite"`
		Subject string `json:"subject"`
		Status  string `json:"status"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(data, &run)
	if run.Suite == "" {
		run.Suite = suite
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Suite       %s\n", run.Suite)
	if run.Subject != "" {
		fmt.Fprintf(&b, "Subject     %s\n", run.Subject)
	}
	if run.ID != "" {
		fmt.Fprintf(&b, "Run         %s\n", run.ID)
	}
	if run.Status != "" {
		fmt.Fprintf(&b, "Status      %s\n", run.Status)
	}
	if run.Error != "" {
		fmt.Fprintf(&b, "Error       %s\n", run.Error)
	}
	fmt.Fprintf(&b, "Context     %s · %s\n", sel.name, sel.target.URL)
	_, err := io.WriteString(w, b.String())
	return err
}

func openWorkspaceURL(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	return cmd.Run()
}

// listening reports whether something accepts connections at address.
func listening(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return false
	}
	conn, err := net.DialTimeout("tcp", u.Host, 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
