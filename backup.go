package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

const backupLimit = 8 << 20
const backupTransferLimit = 700 << 10
const activeDataFile = "active-data.json"

var assignmentFilename = regexp.MustCompile(`^[a-f0-9]{64}\.json$`)
var restoreDirectory = regexp.MustCompile(`^restore-[0-9]+$`)
var automaticBackupName = regexp.MustCompile(`^spoolman-connect-\d{8}T\d{6}\.\d{9}Z\.json$`)

type backupPosition struct {
	Device string `json:"device"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	Serial string `json:"serial,omitempty"`
	Tool   string `json:"tool"`
}

type backupRecord struct {
	Position *backupPosition `json:"position,omitempty"`
	State    assignment      `json:"state"`
}

type backupData struct {
	Format           int                     `json:"format"`
	Created          time.Time               `json:"created"`
	Preferences      settings                `json:"preferences"`
	Statistics       map[string]int64        `json:"statistics"`
	ActiveStatistics string                  `json:"active_statistics,omitempty"`
	Assignments      map[string]backupRecord `json:"assignments"`
}

type backupRequest struct {
	Data  string `json:"data"`
	Token string `json:"token,omitempty"`
}

type backupPreview struct {
	Token    string `json:"token"`
	Records  int    `json:"records"`
	Existing int    `json:"existing"`
	Matched  int    `json:"matched"`
	Pending  int    `json:"pending"`
}

func activeDataDirectory(root string) (string, error) {
	file, err := os.ReadFile(filepath.Join(root, activeDataFile))
	if errors.Is(err, os.ErrNotExist) {
		return root, nil
	}
	if err != nil {
		return "", err
	}
	var name string
	if err := json.Unmarshal(file, &name); err != nil || !restoreDirectory.MatchString(name) {
		return "", errors.New("invalid restore directory")
	}
	active := filepath.Join(root, name)
	info, err := os.Lstat(active)
	if err != nil || !info.IsDir() {
		return "", errors.New("restore directory unavailable")
	}
	return active, nil
}

func (m *module) dataFolder() string {
	if m.activeData != "" {
		return m.activeData
	}
	return m.dataDirectory
}

func portableSettings(cfg settings) settings {
	cfg.URL, cfg.BackupFolder = "", ""
	cfg.BackupEnabled, cfg.BackupHours, cfg.BackupKeep = false, 0, 0
	if cfg.UsageUnit == "" {
		cfg.UsageUnit = "g"
	}
	if cfg.HistoryRetention == "" {
		cfg.HistoryRetention = "90"
	}
	if cfg.StatsRetention == "" {
		cfg.StatsRetention = "365"
	}
	if cfg.StatsMode == "" {
		cfg.StatsMode = "visible"
	}
	return cfg
}

// The write lock keeps the snapshot consistent across assignment files and preferences.
func (m *module) collectBackup(devices []deviceapi.Device) (backupData, error) {
	b := backupData{Format: 1, Preferences: portableSettings(m.configured), Statistics: map[string]int64{}, Assignments: map[string]backupRecord{}}
	dir := filepath.Join(m.dataFolder(), "assignments")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return b, err
	}
	positions := map[string]*backupPosition{}
	if s := m.spool.Load(); s != nil && !s.invalid {
		b.ActiveStatistics = s.statisticsKey()
		for _, d := range devices {
			for _, tool := range positionsForBackup(d) {
				positions[assignmentKey(s, d.ID, tool)] = &backupPosition{Device: d.ID, Name: d.Name, Model: d.Model, Serial: d.Serial, Tool: tool}
			}
		}
	}
	var size int64
	for _, entry := range entries {
		name := entry.Name()
		if !assignmentFilename.MatchString(name) && !statisticsFilename(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return b, err
		}
		if !info.Mode().IsRegular() {
			return b, errors.New("invalid backup source file")
		}
		size += info.Size()
		if size > backupLimit {
			return b, errors.New("backup exceeds size limit")
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return b, err
		}
		if statisticsFilename(name) {
			var generation int64
			if err := json.Unmarshal(data, &generation); err != nil {
				return b, err
			}
			b.Statistics[name] = generation
		} else {
			var a assignment
			if err := json.Unmarshal(data, &a); err != nil {
				return b, err
			}
			b.Assignments[name] = backupRecord{Position: positions[name], State: a}
		}
	}
	return b, nil
}

func positionsForBackup(d deviceapi.Device) []string {
	var ids []string
	for _, tool := range positions(d) {
		ids = append(ids, string(tool.ID))
	}
	return ids
}

func statisticsFilename(name string) bool {
	return strings.HasPrefix(name, "statistics-") && assignmentFilename.MatchString(strings.TrimPrefix(name, "statistics-"))
}

func validBackup(b backupData) bool {
	if b.Format != 1 || b.Assignments == nil || b.Statistics == nil ||
		!validPreferences(b.Preferences) || b.Preferences != portableSettings(b.Preferences) ||
		(b.ActiveStatistics != "" && !statisticsFilename(b.ActiveStatistics)) {
		return false
	}
	for key, record := range b.Assignments {
		a := record.State
		if !assignmentFilename.MatchString(key) || a.Pending < 0 || a.Unassigned < 0 ||
			a.SpoolID < 0 || a.PendingSpool < 0 || (a.Pending > 0 && a.debitSpool() <= 0) ||
			a.Version >= 1<<53-1 || a.Revision >= 1<<53-1 ||
			a.PendingPrint.MM < 0 || (a.Baseline != nil && a.Baseline.MM < 0) {
			return false
		}
		for _, print := range a.Prints {
			if print.MM < 0 {
				return false
			}
		}
		for _, entry := range a.History {
			if entry.MM < 0 || entry.Grams < 0 || entry.SpoolID < 0 {
				return false
			}
		}
		for date, usage := range a.UsageDays {
			if _, err := time.Parse(time.DateOnly, date); err != nil || !usage.Total.nonnegative() {
				return false
			}
			for _, categories := range []map[string]usageTotals{usage.Materials, usage.Colors} {
				for _, totals := range categories {
					if !totals.nonnegative() {
						return false
					}
				}
			}
		}
	}
	for key, generation := range b.Statistics {
		if !statisticsFilename(key) || generation < 0 {
			return false
		}
	}
	return true
}

func restorePosition(s *spoolman, source *backupPosition, devices []deviceapi.Device) (string, bool) {
	if s == nil || s.invalid || source == nil {
		return "", false
	}
	var compatible []string
	for _, device := range devices {
		if device.Retired || !slices.Contains(positionsForBackup(device), source.Tool) {
			continue
		}
		if device.ID == source.Device && (source.Serial == "" || device.Serial == source.Serial) {
			return assignmentKey(s, device.ID, source.Tool), true
		}
		if source.Serial != "" && device.Serial == source.Serial && device.Model == source.Model ||
			source.Serial == "" && source.Name != "" && device.Name == source.Name && device.Model == source.Model {
			compatible = append(compatible, device.ID)
		}
	}
	if len(compatible) != 1 {
		return "", false
	}
	return assignmentKey(s, compatible[0], source.Tool), true
}

func (m *module) prepareRestore(b, current backupData, devices []deviceapi.Device) (map[string]assignment, backupPreview, error) {
	s := m.spool.Load()
	preview := backupPreview{Records: len(b.Assignments), Existing: len(current.Assignments)}
	assignments := make(map[string]assignment, len(b.Assignments))
	for key, record := range b.Assignments {
		if mapped, ok := restorePosition(s, record.Position, devices); ok {
			key = mapped
			preview.Matched++
		} else if record.Position != nil {
			return nil, preview, errors.New("printer or tool unavailable")
		}
		if _, exists := assignments[key]; exists {
			return nil, preview, errors.New("duplicate target assignment")
		}
		a := record.State
		a.Baseline, a.Attempt = nil, nil
		a.Assigned, a.LastPrint, a.DialFailures, a.NextAttempt = 0, 0, 0, time.Time{}
		if a.Pending > 0 {
			preview.Pending++
			a.PendingReason = "unconfirmed"
		}
		previous := current.Assignments[key].State
		a.Version, a.Revision = max(a.Version, previous.Version)+1, max(a.Revision, previous.Revision)+1
		assignments[key] = a
	}
	// Invalidate outstanding forms for records removed by the restore, too.
	for key, record := range current.Assignments {
		if _, exists := assignments[key]; !exists {
			assignments[key] = assignment{Version: record.State.Version + 1, Revision: record.State.Revision + 1}
		}
	}
	data, err := json.Marshal([]any{b, current, m.preferenceVersion, m.dataFolder(), assignments})
	if err != nil {
		return nil, preview, err
	}
	preview.Token = fmt.Sprintf("%x", sha256.Sum256(data))
	return assignments, preview, nil
}

func (m *module) backupAccess(w http.ResponseWriter, r *http.Request) bool {
	if !m.canEditInventory(r) {
		problem(w, 403, "Für Datensicherungen fehlt die Berechtigung.")
		return false
	}
	return true
}

func (m *module) dataBackup(w http.ResponseWriter, r *http.Request) {
	if !m.backupAccess(w, r) {
		return
	}
	devices, err := m.devices(r.Context(), "")
	if err != nil {
		backupFailure(w, err, "export_devices")
		return
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.dataDirectory == "" {
		problem(w, 503, "Datenverzeichnis noch nicht verfügbar.")
		return
	}
	b, err := m.collectBackup(devices)
	if err != nil {
		backupFailure(w, err, "export")
		return
	}
	b.Created = time.Now().UTC()
	data, err := marshalBackup(b)
	if err != nil {
		backupFailure(w, err, "export")
		return
	}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	_, writeErr := writer.Write(data)
	if err := errors.Join(writeErr, writer.Close()); err != nil {
		backupFailure(w, err, "export_compress")
		return
	}
	if compressed.Len() > backupTransferLimit {
		codedProblem(w, 413, "BACKUP_LIMIT", "Die Sicherung überschreitet das Übertragungslimit.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonResponse(w, map[string]string{"data": base64.StdEncoding.EncodeToString(compressed.Bytes())})
}

func marshalBackup(b backupData) ([]byte, error) {
	data, err := json.Marshal(b)
	if err == nil && len(data) > backupLimit-1024 {
		err = errors.New("backup exceeds size limit")
	}
	return data, err
}

func (m *module) previewBackup(w http.ResponseWriter, r *http.Request) { m.importBackup(w, r, false) }
func (m *module) restoreBackup(w http.ResponseWriter, r *http.Request) { m.importBackup(w, r, true) }

func decodeBackup(encoded string) (backupData, error) {
	var b backupData
	if len(encoded) > base64.StdEncoding.EncodedLen(backupTransferLimit) {
		return b, errors.New("backup exceeds transfer limit")
	}
	compressed := base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded))
	reader, err := gzip.NewReader(compressed)
	if err != nil {
		return b, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, backupLimit+1))
	if err != nil {
		return b, err
	}
	if len(data) > backupLimit {
		return b, errors.New("backup exceeds size limit")
	}
	err = json.Unmarshal(data, &b)
	return b, err
}

func (m *module) importBackup(w http.ResponseWriter, r *http.Request, apply bool) {
	if !m.backupAccess(w, r) {
		return
	}
	var request backupRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, routesapi.MaxModuleBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&request); err != nil || dec.Decode(new(any)) != io.EOF {
		codedProblem(w, 400, "BACKUP_INVALID", "Ungültige Spoolman-Connect-Sicherungsdatei.")
		return
	}
	backup, err := decodeBackup(request.Data)
	if err != nil || !validBackup(backup) {
		codedProblem(w, 400, "BACKUP_INVALID", "Ungültige Spoolman-Connect-Sicherungsdatei.")
		return
	}
	devices, err := m.devices(r.Context(), "")
	if err != nil {
		backupFailure(w, err, "restore_devices")
		return
	}
	for _, d := range devices {
		var state string
		_ = json.Unmarshal(d.State["/state"], &state)
		if d.Connected && activeJobState(state) {
			codedProblem(w, 409, "BACKUP_PRINTING", "Warte, bis die laufenden Drucke fertig sind.")
			return
		}
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.dataDirectory == "" {
		problem(w, 503, "Datenverzeichnis noch nicht verfügbar.")
		return
	}
	if s := m.spool.Load(); s == nil || s.invalid {
		codedProblem(w, 409, "BACKUP_ENDPOINT", "Richte zuerst die Spoolman-Adresse ein.")
		return
	}
	current, err := m.collectBackup(devices)
	if err != nil {
		backupFailure(w, err, "restore_current")
		return
	}
	records, preview, err := m.prepareRestore(backup, current, devices)
	if err != nil {
		codedProblem(w, 409, "BACKUP_MATCH", "Drucker und Werkzeuge der Sicherung müssen eindeutig zugeordnet werden können.")
		return
	}
	if !apply {
		jsonResponse(w, preview)
		return
	}
	if request.Token != preview.Token {
		codedProblem(w, 409, "BACKUP_CHANGED", "Daten haben sich geändert. Prüfe die Vorschau erneut.")
		return
	}
	if err := m.activateRestore(backup, records); err != nil {
		backupFailure(w, err, "restore_save")
		return
	}
	log.Printf("Spoolman event=backup_restored records=%d matched=%d pending=%d", preview.Records, preview.Matched, preview.Pending)
	jsonResponse(w, map[string]bool{"saved": true})
}

func (m *module) activateRestore(b backupData, assignments map[string]assignment) error {
	version := nextPreferenceVersion(m.preferenceVersion)
	name := "restore-" + version
	dir := filepath.Join(m.dataDirectory, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	active := false
	defer func() {
		if !active {
			_ = os.RemoveAll(dir)
		}
	}()
	state := filepath.Join(dir, "assignments")
	if err := os.Mkdir(state, 0700); err != nil {
		return err
	}
	for key, a := range assignments {
		if err := writeJSON(state, key, a); err != nil {
			return err
		}
	}
	activeKey := m.spool.Load().statisticsKey()
	for key, generation := range b.Statistics {
		if key == activeKey {
			continue
		}
		if err := writeJSON(state, key, generation); err != nil {
			return err
		}
	}
	sourceKey := b.ActiveStatistics
	if sourceKey == "" {
		sourceKey = activeKey
	}
	if err := writeJSON(state, activeKey, b.Statistics[sourceKey]); err != nil {
		return err
	}
	cfg := b.Preferences
	current := m.configured
	cfg.BackupEnabled, cfg.BackupFolder, cfg.BackupHours, cfg.BackupKeep =
		current.BackupEnabled, current.BackupFolder, current.BackupHours, current.BackupKeep
	if err := writeJSON(dir, preferencesFile, storedPreferences{Version: version, Values: cfg}); err != nil {
		return err
	}
	cfg.URL = current.URL
	s, policy, err := runtimeSettings(cfg, state)
	if err != nil {
		return err
	}
	if err := writeJSON(m.dataDirectory, activeDataFile, name); err != nil {
		return err
	}
	active = true
	m.activeData, m.preferenceVersion = dir, version
	m.publishSettings(cfg, s, policy)
	return nil
}

func backupFailure(w http.ResponseWriter, err error, stage string) {
	logFailure("backup_failed", err, "stage=%s", stage)
	problem(w, 503, "Die Datensicherung konnte nicht verarbeitet werden.")
}

func validBackupPreferences(cfg settings) bool {
	return (cfg.BackupHours == 0 || cfg.BackupHours >= 1 && cfg.BackupHours <= 720) &&
		(cfg.BackupKeep == 0 || cfg.BackupKeep >= 1 && cfg.BackupKeep <= 100) &&
		len(cfg.BackupFolder) <= 1024 &&
		(cfg.BackupFolder == "" || filepath.IsAbs(cfg.BackupFolder) &&
			filepath.IsLocal(filepath.Base(filepath.Clean(cfg.BackupFolder))) &&
			!strings.ContainsAny(cfg.BackupFolder, "\x00\r\n") &&
			!strings.HasPrefix(cfg.BackupFolder, `\\`) && !strings.HasPrefix(cfg.BackupFolder, "//"))
}

func openBackupRoot(root, configured string) (*os.Root, error) {
	parent := root
	if configured != "" {
		parent = configured
	}
	base, err := os.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	const folder = "spoolman-connect-backups"
	if err := base.Mkdir(folder, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := base.Lstat(folder)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("invalid backup directory")
	}
	return base.OpenRoot(folder)
}

func (m *module) followBackups(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		var now time.Time
		select {
		case <-ctx.Done():
			return
		case now = <-ticker.C:
		case <-m.backupWake:
			now = time.Now()
		}
		if err := m.automaticBackup(ctx, now.UTC()); err != nil {
			logFailure("backup_failed", err, "stage=automatic")
		}
	}
}

func (m *module) automaticBackup(ctx context.Context, now time.Time) error {
	m.backupRun.Lock()
	defer m.backupRun.Unlock()
	m.writes.Lock()
	config, directory, version := m.configured, m.dataDirectory, m.preferenceVersion
	m.writes.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !config.BackupEnabled || directory == "" {
		return nil
	}
	hours, keep := config.BackupHours, config.BackupKeep
	if hours == 0 {
		hours = 24
	}
	if keep == 0 {
		keep = 7
	}
	root, err := openBackupRoot(directory, config.BackupFolder)
	if err != nil {
		return err
	}
	defer root.Close()
	folder, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := folder.ReadDir(-1)
	_ = folder.Close()
	if err != nil {
		return err
	}
	var backups []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && automaticBackupName.MatchString(entry.Name()) {
			backups = append(backups, entry.Name())
		}
	}
	slices.Sort(backups)
	const stamp = "20060102T150405.000000000Z"
	now = now.UTC()
	name := "spoolman-connect-" + now.Format(stamp) + ".json"
	past, exact := slices.BinarySearch(backups, name)
	if exact {
		past++
	}
	next := now.Add(-time.Duration(hours) * time.Hour)
	for i := past - 1; i >= 0; i-- {
		last, err := time.Parse(stamp, strings.TrimSuffix(strings.TrimPrefix(backups[i], "spoolman-connect-"), ".json"))
		if err == nil && !last.After(next) {
			break
		}
		if err == nil && m.verifiedBackup.valid(root, backups[i]) {
			return pruneBackupCandidates(root, backups, past, keep)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	devices, err := m.devices(ctx, "")
	if err != nil {
		return err
	}
	m.writes.Lock()
	if m.configured != config || m.dataDirectory != directory || m.preferenceVersion != version {
		m.writes.Unlock()
		return nil
	}
	b, err := m.collectBackup(devices)
	m.writes.Unlock()
	if err != nil {
		return err
	}
	b.Created = now
	data, err := marshalBackup(b)
	if err != nil {
		return err
	}
	if err := writeAutomaticBackup(root, name, data); err != nil {
		return err
	}
	backups = slices.Insert(backups, past, name)
	log.Printf("Spoolman event=automatic_backup_saved records=%d keep=%d", len(b.Assignments), keep)
	return pruneBackupCandidates(root, backups, past+1, keep)
}

func pruneBackupCandidates(root *os.Root, backups []string, past, keep int) error {
	if len(backups) <= keep {
		return nil
	}
	// Prefer a recent backup on the corrected clock over backups dated in the future.
	backups = append(slices.Clone(backups[past:]), backups[:past]...)
	backups = slices.DeleteFunc(backups, func(name string) bool { return !isAutomaticBackup(root, name) })
	for _, name := range backups[:max(0, len(backups)-keep)] {
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	return nil
}

type backupVerification struct {
	directory string
	info      os.FileInfo
}

func (v *backupVerification) valid(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if v.directory == root.Name() && v.info != nil && v.info.Name() == name &&
		v.info.Size() == info.Size() && v.info.ModTime().Equal(info.ModTime()) && os.SameFile(v.info, info) {
		return true
	}
	if !isAutomaticBackup(root, name) {
		return false
	}
	*v = backupVerification{directory: root.Name(), info: info}
	return true
}

// Backups are immutable, with a unique timestamped name. A partial write is
// removed on error and ignored by later runs if the process stops mid-write.
func writeAutomaticBackup(root *os.Root, name string, data []byte) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
	}
	return err
}

func isAutomaticBackup(root *os.Root, name string) bool {
	data, err := root.Open(name)
	if err != nil {
		return false
	}
	defer data.Close()
	var header struct {
		Format  int       `json:"format"`
		Created time.Time `json:"created"`
	}
	decoder := json.NewDecoder(io.LimitReader(data, backupLimit+1))
	return decoder.Decode(&header) == nil && header.Format == 1 &&
		name == "spoolman-connect-"+header.Created.UTC().Format("20060102T150405.000000000Z")+".json"
}
