// Package extension wires the Prusa host to inventory, tracking, and storage.
package extension

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/backuptransfer"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

const Name = "spoolman-connect"
const version = "0.7.0"

type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return os.Stdin.Close() }

type printerService interface {
	List(context.Context, deviceapi.ListParams) (deviceapi.Page, error)
	Get(context.Context, deviceapi.GetParams) (deviceapi.Device, error)
}

type permissionService interface {
	Check(context.Context, accessapi.CheckParams) (accessapi.Decision, error)
}

type module struct {
	database          *storage.Store
	databaseGrant     *wirerpc.DatabaseGrant
	databaseState     *wirerpc.DatabaseState
	fleet             printerService
	access            permissionService
	spool             atomic.Pointer[spoolman]
	printPolicy       atomic.Pointer[printPreferences]
	dataDirectory     string
	activeData        string
	configured        settings
	preferenceVersion string
	writes            sync.RWMutex
	positionWrites    [64]sync.Mutex
	storeLocks        assignmentStoreLocks
	backupWake        chan struct{}
	backupRun         sync.Mutex
	verifiedBackup    backupVerification
	backupDownloads   backuptransfer.Store
	backupUploads     backuptransfer.Store
	trackingFeed      trackingFeed
	trackingWake      chan struct{}
	endpointWake      chan struct{}
}

// Run starts the extension over the host stdio protocol.
func Run(openAPI []byte) error {
	// Leave room for SQLite/native allocations and the OS working set inside the
	// advertised budget. Honor a lower limit supplied by the operator.
	if debug.SetMemoryLimit(-1) > 300<<20 {
		debug.SetMemoryLimit(300 << 20)
	}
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
	m := &module{fleet: deviceapi.NewClient(conn), access: accessapi.NewClient(conn), backupWake: make(chan struct{}, 1),
		trackingFeed: trackingConnection{conn}, trackingWake: make(chan struct{}, 1), endpointWake: make(chan struct{}, 1)}
	methods[wirerpc.MethodInfo] = func(context.Context, wirerpc.Call) (any, error) {
		return routesapi.Describe(wirerpc.Info{Name: Name, Version: version, Contract: wirerpc.Contract,
			Serves: []wirerpc.Method{wirerpc.MethodConfigure}}, openAPI)
	}
	methods[wirerpc.MethodConfigure] = wirerpc.ConfigureReporting(m.configureReporting)
	background, cancelBackground := context.WithCancel(ctx)
	var workers sync.WaitGroup
	methods[wirerpc.MethodShutdown] = func(context.Context, wirerpc.Call) (any, error) {
		cancelBackground()
		workers.Wait()
		return nil, nil
	}
	methods[routesapi.MethodServe] = routesapi.Serve(m.routes())
	workers.Go(func() { m.follow(background) })
	workers.Go(func() { m.followBackups(background) })
	workers.Go(func() { m.observeEndpoint(background) })
	err = conn.Serve(ctx)
	cancelBackground()
	workers.Wait()
	if m.database != nil {
		err = errors.Join(err, m.database.Close())
	}
	return err
}
