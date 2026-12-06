package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

const name = "spoolman-connect"
const version = "0.2.3"

//go:embed openapi.json
var openAPI []byte

type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return os.Stdin.Close() }

type module struct {
	fleet       *deviceapi.Client
	access      *accessapi.Client
	spool       atomic.Pointer[spoolman]
	printPolicy atomic.Pointer[printPreferences]
	writes      sync.Mutex
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, name+":", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	line, err := (wire.Handshake{Protocol: wire.ProtocolMajor, MinMinor: wire.MinMinor, MaxMinor: wire.MaxMinor, Address: wire.StdioAddress}).Line()
	if err != nil {
		return err
	}
	if _, err := os.Stdout.WriteString(line); err != nil {
		return err
	}
	methods := wirerpc.Methods{}
	conn, err := wirerpc.NewConn(stdio{}, wirerpc.Options{Role: wirerpc.RoleChild, Methods: methods})
	if err != nil {
		return err
	}
	m := &module{fleet: deviceapi.NewClient(conn), access: accessapi.NewClient(conn)}
	methods[wirerpc.MethodInfo] = func(context.Context, wirerpc.Call) (any, error) {
		return routesapi.Describe(wirerpc.Info{Name: name, Version: version, Contract: wirerpc.Contract,
			Serves: []wirerpc.Method{wirerpc.MethodConfigure}}, openAPI)
	}
	methods[wirerpc.MethodConfigure] = wirerpc.ConfigureGranted(m.configure)
	methods[wirerpc.MethodShutdown] = func(context.Context, wirerpc.Call) (any, error) { return nil, nil }
	methods[routesapi.MethodServe] = routesapi.Serve(m.routes())
	go m.follow(ctx)
	return conn.Serve(ctx)
}

type settings struct {
	URL              string `json:"spoolman_url"`
	Confirm          *bool  `json:"confirm_spool_before_print"`
	MaterialWarning  *bool  `json:"preflight_material_warning"`
	SpoolSuggestions *bool  `json:"preflight_spool_suggestions"`
}

type printPreferences struct {
	Confirm          bool `json:"confirm"`
	MaterialWarning  bool `json:"material_warning"`
	SpoolSuggestions bool `json:"spool_suggestions"`
}

func (m *module) configure(_ context.Context, cfg settings, grants wirerpc.Grants) error {
	m.writes.Lock()
	defer m.writes.Unlock()
	policy := &printPreferences{
		Confirm:          cfg.Confirm == nil || *cfg.Confirm,
		MaterialWarning:  cfg.MaterialWarning == nil || *cfg.MaterialWarning,
		SpoolSuggestions: cfg.SpoolSuggestions == nil || *cfg.SpoolSuggestions,
	}
	m.printPolicy.Store(policy)
	log.Printf("Spoolman event=print_preferences confirm=%t material_warning=%t spool_suggestions=%t",
		policy.Confirm, policy.MaterialWarning, policy.SpoolSuggestions)
	if grants.Data == "" {
		return fmt.Errorf("the module requires its data directory")
	}
	directory := filepath.Join(grants.Data, "assignments")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	raw := strings.TrimSpace(cfg.URL)
	if raw == "" {
		m.spool.Store(nil)
		log.Print("Spoolman: waiting for spoolman_url")
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		m.spool.Store(&spoolman{invalid: true})
		log.Print("Spoolman: invalid spoolman_url")
		return nil
	}
	u.Path = strings.TrimRight(u.Path, "/")
	m.spool.Store(&spoolman{base: strings.TrimRight(u.String(), "/"), directory: directory, client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}})
	log.Printf("Spoolman: configured endpoint %s://%s", u.Scheme, u.Host)
	return nil
}
