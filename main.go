package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/backuptransfer"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

const name = "spoolman-connect"
const version = "0.6.0"

//go:embed openapi.json
var openAPI []byte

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

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, name+":", err)
		os.Exit(1)
	}
}

func run() error {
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
		return routesapi.Describe(wirerpc.Info{Name: name, Version: version, Contract: wirerpc.Contract,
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

type settings struct {
	BackupEnabled     bool   `json:"backup_enabled"`
	BackupHours       int    `json:"backup_hours"`
	BackupKeep        int    `json:"backup_keep"`
	BackupFolder      string `json:"backup_folder"`
	URL               string `json:"spoolman_url,omitempty"`
	HistoryRetention  string `json:"history_retention"`
	StatsRetention    string `json:"statistics_retention"`
	StatsMode         string `json:"statistics_mode"`
	UsageUnit         string `json:"usage_unit"`
	LogBookings       *bool  `json:"log_successful_bookings"`
	LogUnassigned     *bool  `json:"log_unassigned_usage"`
	CheckBookingHints bool   `json:"retry_unconfirmed_bookings"`
	Confirm           *bool  `json:"confirm_spool_before_print"`
	MaterialWarning   *bool  `json:"preflight_material_warning"`
	SpoolSuggestions  *bool  `json:"preflight_spool_suggestions"`
}

type printPreferences struct {
	Confirm          bool   `json:"confirm"`
	MaterialWarning  bool   `json:"material_warning"`
	SpoolSuggestions bool   `json:"spool_suggestions"`
	UsageUnit        string `json:"usage_unit"`
	StatsMode        string `json:"statistics_mode,omitempty"`
}

func (m *module) configureReporting(ctx context.Context, cfg settings, grants wirerpc.Grants) (wirerpc.Configured, error) {
	if grants.Database == nil {
		return wirerpc.Configured{}, errors.New("the module requires its granted database")
	}
	if err := m.configure(ctx, cfg, grants); err != nil {
		return wirerpc.Configured{}, err
	}
	m.writes.RLock()
	defer m.writes.RUnlock()
	return wirerpc.Configured{Database: m.databaseState}, nil
}

func (m *module) configure(ctx context.Context, cfg settings, grants wirerpc.Grants) error {
	m.writes.Lock()
	defer m.writes.Unlock()
	if grants.Data == "" {
		return fmt.Errorf("the module requires its data directory")
	}
	active := grants.Data
	var err error
	db, report := m.database, m.databaseState
	opened := false
	defer func() {
		if opened {
			_ = db.Close()
		}
	}()
	if grants.Database != nil {
		if m.databaseGrant != nil && (*m.databaseGrant != *grants.Database || m.dataDirectory != grants.Data) {
			return errors.New("restart the extension to change its database grant")
		}
		if db == nil {
			db, report, err = storage.Open(ctx, *grants.Database)
			if err != nil {
				return fmt.Errorf("open granted Spoolman Connect database: %w", err)
			}
			opened = true
			if _, err := readMetadataContext(ctx, db, "", importedLegacy); errors.Is(err, os.ErrNotExist) {
				active, err = activeDataDirectory(grants.Data)
				if err != nil {
					return err
				}
				if err := importLegacy(ctx, db, grants.Data, active); err != nil {
					return fmt.Errorf("import legacy Spoolman Connect data: %w", err)
				}
			} else if err != nil {
				return err
			}
		} else {
			active = m.activeData
		}
	} else {
		active, err = activeDataDirectory(grants.Data)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(active, "assignments"), 0700); err != nil {
			return err
		}
	}
	directory := filepath.Join(active, "assignments")
	var saved storedPreferences
	data, err := readMetadataContext(ctx, db, active, preferencesFile)
	if err == nil {
		if err := json.Unmarshal(data, &saved); err != nil {
			return fmt.Errorf("read Spoolman Connect preferences: %w", err)
		}
		if saved.SchemaVersion != 0 && saved.SchemaVersion != dataSchemaVersion {
			return errors.New("unsupported preferences schema version")
		}
		saved.Values.URL = cfg.URL
		if saved.Values.BackupFolder != "" {
			log.Print("Spoolman event=legacy_backup_folder_ignored")
			saved.Values.BackupFolder = ""
		}
		cfg = saved.Values
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s, policy, err := runtimeSettings(cfg, directory)
	if err != nil {
		return err
	}
	if s != nil && !s.invalid {
		s.database = db
		if err := s.bindEndpoint(ctx, grants.Data); err != nil {
			if previous := m.spool.Load(); previous != nil && previous.base != s.base {
				m.spool.Store(nil)
			}
			return err
		}
	}
	if m.dataDirectory == "" {
		if db == nil {
			if err := cleanupAssignmentFiles(directory); err != nil {
				logFailure("assignment_cleanup_failed", err, "")
			}
		}
		if err := backuptransfer.Cleanup(grants.Data); err != nil {
			logFailure("backup_transfer_cleanup_failed", err, "")
		}
	}
	if m.dataDirectory == "" && active != grants.Data {
		if err := pruneRestoreDirectories(grants.Data, filepath.Base(active)); err != nil {
			logFailure("restore_cleanup_failed", err, "")
		}
	}
	m.database, m.databaseState = db, report
	if grants.Database != nil {
		grant := *grants.Database
		m.databaseGrant = &grant
	}
	opened = false
	m.dataDirectory, m.activeData, m.preferenceVersion = grants.Data, active, saved.Version
	m.publishSettings(cfg, s, policy)
	return nil
}

// Caller holds the write lock.
func (m *module) publishSettings(cfg settings, s *spoolman, policy *printPreferences) {
	if s != nil {
		s.storeLocks = &m.storeLocks
	}
	if previous := m.spool.Load(); previous != nil && s != nil &&
		!previous.invalid && !s.invalid && previous.base == s.base && previous.directory == s.directory {
		previous.profiles.Range(func(key, value any) bool {
			s.profiles.Store(key, value)
			return true
		})
	}
	m.configured = cfg
	m.printPolicy.Store(policy)
	m.spool.Store(s)
	m.wakeEndpoint()
	select {
	case m.trackingWake <- struct{}{}:
	default:
	}
	if cfg.BackupEnabled {
		select {
		case m.backupWake <- struct{}{}:
		default:
		}
	}
	log.Printf("Spoolman event=print_preferences confirm=%t material_warning=%t spool_suggestions=%t",
		policy.Confirm, policy.MaterialWarning, policy.SpoolSuggestions)
}

func runtimeSettings(cfg settings, directory string) (*spoolman, *printPreferences, error) {
	policy := &printPreferences{
		Confirm:          cfg.Confirm == nil || *cfg.Confirm,
		MaterialWarning:  cfg.MaterialWarning == nil || *cfg.MaterialWarning,
		SpoolSuggestions: cfg.SpoolSuggestions == nil || *cfg.SpoolSuggestions,
		UsageUnit:        "g",
	}
	if strings.EqualFold(strings.TrimSpace(cfg.UsageUnit), "mm") {
		policy.UsageUnit = "mm"
	}
	if cfg.StatsMode == "hidden" || cfg.StatsMode == "paused" {
		policy.StatsMode = cfg.StatsMode
	}
	raw := strings.TrimSpace(cfg.URL)
	if raw == "" {
		log.Print("Spoolman: waiting for spoolman_url")
		return nil, policy, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		log.Print("Spoolman: invalid spoolman_url")
		return &spoolman{invalid: true}, policy, nil
	}
	u.Path = strings.TrimRight(u.Path, "/")
	retention := 90
	switch strings.TrimSpace(cfg.HistoryRetention) {
	case "30":
		retention = 30
	case "180":
		retention = 180
	case "unlimited":
		retention = -1
	}
	s := &spoolman{base: strings.TrimRight(u.String(), "/"), directory: directory, checkBookingHints: cfg.CheckBookingHints,
		historyRetention: retention,
		statsRetention:   statisticsRetention(cfg.StatsRetention), statsMode: policy.StatsMode,
		usageUnit: policy.UsageUnit, quietBookings: cfg.LogBookings != nil && !*cfg.LogBookings,
		quietUnassigned: cfg.LogUnassigned != nil && !*cfg.LogUnassigned, client: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}
	log.Printf("Spoolman: configured endpoint %s://%s", u.Scheme, u.Host)
	return s, policy, nil
}
