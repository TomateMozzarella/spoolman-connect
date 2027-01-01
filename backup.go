package main

import (
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/tomatemozzarella/spoolman-connect/internal/backuptransfer"
	"github.com/tomatemozzarella/spoolman-connect/internal/jsonstore"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

const backupLimit = 64 << 20
const backupCompressedLimit = backupLimit + 1<<20
const activeDataFile = "active-data.json"

var errBackupLimit = errors.New("backup exceeds size limit")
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
	Data   string `json:"data"`
	Upload string `json:"upload,omitempty"`
	Token  string `json:"token,omitempty"`
}

type backupPart struct {
	Transfer string `json:"transfer,omitempty"`
	Data     []byte `json:"data,omitempty"`
	Size     int    `json:"size,omitempty"`
	Offset   int    `json:"offset,omitempty"`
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

// JSON needs an exclusive lock. SQL exports can use a read transaction while
// tracking continues, with only the runtime and preferences held stable.
func (m *module) lockBackupRead() func() {
	m.writes.RLock()
	if m.database != nil {
		return m.writes.RUnlock
	}
	m.writes.RUnlock()
	m.writes.Lock()
	return m.writes.Unlock
}

func (m *module) collectBackup(devices []deviceapi.Device) (backupData, error) {
	return m.collectBackupContext(context.Background(), devices)
}
func (m *module) collectBackupContext(ctx context.Context, devices []deviceapi.Device) (backupData, error) {
	b := backupData{Format: 1, Preferences: portableSettings(m.configured), Statistics: map[string]int64{}, Assignments: map[string]backupRecord{}}
	positions := map[string]*backupPosition{}
	if s := m.spool.Load(); s != nil && !s.invalid {
		b.ActiveStatistics = s.statisticsKey()
		for _, d := range devices {
			if d.Retired {
				continue
			}
			for _, tool := range positionsForBackup(d) {
				positions[assignmentKey(s, d.ID, tool)] = &backupPosition{Device: d.ID, Name: d.Name, Model: d.Model, Serial: d.Serial, Tool: tool}
			}
		}
	}
	s := m.spool.Load()
	if b.ActiveStatistics == "" {
		return b, nil
	}
	if s.database != nil {
		err := s.database.Snapshot(ctx, func(snapshot *storage.Snapshot) error {
			data, err := snapshot.Metadata(b.ActiveStatistics)
			if errors.Is(err, sql.ErrNoRows) {
				err = os.ErrNotExist
			}
			return fillBackup(&b, positions, []byte(data), err, func(key string, limit int64) (assignment, int64, error) {
				return decodeDatabasePosition(snapshot.Position(key, limit))
			})
		})
		return b, err
	}
	data, err := readMetadata(nil, s.directory, b.ActiveStatistics)
	err = fillBackup(&b, positions, data, err, func(key string, limit int64) (assignment, int64, error) {
		info, err := os.Lstat(filepath.Join(s.directory, key))
		if err != nil {
			return assignment{}, 0, err
		}
		if !info.Mode().IsRegular() {
			return assignment{}, 0, errors.New("invalid backup source file")
		}
		return s.readPosition(key, limit)
	})
	return b, err
}

func fillBackup(b *backupData, positions map[string]*backupPosition, data []byte, err error,
	read func(string, int64) (assignment, int64, error)) error {
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		var generation int64
		if err := json.Unmarshal(data, &generation); err != nil {
			return err
		}
		b.Statistics[b.ActiveStatistics] = generation
	}
	size := int64(len(data))
	for key, position := range positions {
		if size >= backupLimit {
			return errBackupLimit
		}
		a, n, err := read(key, backupLimit-size)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		size += n
		if size > backupLimit {
			return errBackupLimit
		}
		b.Assignments[key] = backupRecord{Position: position, State: a}
	}
	return nil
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
		if !assignmentFilename.MatchString(key) || !validCorrection(a) || a.Pending < 0 || a.Unassigned < 0 ||
			(a.SchemaVersion != 0 && a.SchemaVersion != dataSchemaVersion) ||
			a.SpoolID < 0 || a.PendingSpool < 0 || (a.Pending > 0 && a.DebitSpool() <= 0) ||
			a.Version >= 1<<53-1 || a.Revision >= 1<<53-1 ||
			a.PendingPrint.MM < 0 || a.PendingPrint.Section < 0 || (a.Baseline != nil && a.Baseline.MM < 0) {
			return false
		}
		for _, point := range a.Checkpoints {
			if point.MM < 0 || point.Section < 2 || point.Dialog == "" || point.Job == "" || point.At.IsZero() {
				return false
			}
		}
		for _, m := range a.Measured {
			if m.SpoolID < 0 || m.MM <= 0 || m.Section < 0 {
				return false
			}
		}
		for _, print := range a.Prints {
			if print.MM < 0 || print.Section < 0 {
				return false
			}
		}
		for _, entry := range a.History {
			if entry.MM < 0 || entry.Section < 0 || entry.Grams < 0 || entry.SpoolID < 0 || !entry.ValidShares() {
				return false
			}
		}
		for date, usage := range a.UsageDays {
			if _, err := time.Parse(time.DateOnly, date); err != nil || !usage.Total.Nonnegative() {
				return false
			}
			for _, categories := range []map[string]usageTotals{usage.Materials, usage.Colors} {
				for _, totals := range categories {
					if !totals.Nonnegative() {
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

func restoreDevice(source *backupPosition, devices []deviceapi.Device) (string, bool) {
	if source == nil {
		return "", false
	}
	var compatible []string
	for _, device := range devices {
		if device.Retired || !slices.Contains(positionsForBackup(device), source.Tool) {
			continue
		}
		if device.ID == source.Device && (source.Serial == "" || device.Serial == source.Serial) {
			return device.ID, true
		}
		if source.Serial != "" && device.Serial == source.Serial && device.Model == source.Model ||
			source.Serial == "" && source.Name != "" && device.Name == source.Name && device.Model == source.Model {
			compatible = append(compatible, device.ID)
		}
	}
	if len(compatible) != 1 {
		return "", false
	}
	return compatible[0], true
}

func (m *module) prepareRestore(b, current backupData, targets map[string]string) (map[string]assignment, backupPreview, error) {
	preview := backupPreview{Records: len(b.Assignments), Existing: len(current.Assignments)}
	assignments := make(map[string]assignment, len(b.Assignments))
	sourceKey := b.ActiveStatistics
	if sourceKey == "" {
		sourceKey = current.ActiveStatistics
	}
	sourceGeneration := b.Statistics[sourceKey]
	generation := current.Statistics[current.ActiveStatistics]
	for source, record := range b.Assignments {
		key := targets[source]
		preview.Matched++
		if _, exists := assignments[key]; exists {
			return nil, preview, errors.New("duplicate target assignment")
		}
		a := record.State
		if a.StatsGeneration != sourceGeneration {
			a.UsageDays = nil
		}
		// The target has its own statistics reset marker. Keep only shares
		// represented by the restored totals, without changing the backup.
		a.History = slices.Clone(a.History)
		for i := range a.History {
			a.History[i].RestoreShares(sourceGeneration, generation)
		}
		a.StatsGeneration = generation
		a.OpenMeasurements()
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
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	if err := encoder.Encode([]any{m.preferenceVersion, m.dataFolder(), targets}); err != nil {
		return nil, preview, err
	}
	for _, snapshot := range []backupData{b, current} {
		if err := hashBackup(encoder, snapshot); err != nil {
			return nil, preview, err
		}
	}
	preview.Token = fmt.Sprintf("%x", hash.Sum(nil))
	return assignments, preview, nil
}

// Encode records incrementally. A JSON encoder still buffers each value it
// encodes, so encoding the full backup into the hash would use a large buffer.
func hashBackup(encoder *json.Encoder, snapshot backupData) error {
	records := snapshot.Assignments
	snapshot.Assignments = nil
	if err := encoder.Encode(snapshot); err != nil {
		return err
	}
	if err := encoder.Encode(len(records)); err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(records)) {
		record := records[key]
		history, days, prints := record.State.History, record.State.UsageDays, record.State.Prints
		record.State.History, record.State.UsageDays, record.State.Prints = nil, nil, nil
		if err := encoder.Encode([]any{key, record, len(history), len(days), len(prints)}); err != nil {
			return err
		}
		for _, entry := range history {
			if err := encoder.Encode(entry); err != nil {
				return err
			}
		}
		for _, date := range slices.Sorted(maps.Keys(days)) {
			if err := encoder.Encode([]any{date, days[date]}); err != nil {
				return err
			}
		}
		for _, job := range slices.Sorted(maps.Keys(prints)) {
			if err := encoder.Encode([]any{job, prints[job]}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *module) backupAccess(w http.ResponseWriter, r *http.Request) bool {
	if !m.canEditInventory(r) {
		httpapi.Problem(w, 403, "Permission to back up extension data is required.")
		return false
	}
	return true
}

func (m *module) dataBackup(w http.ResponseWriter, r *http.Request) {
	if !m.backupAccess(w, r) {
		return
	}
	if !m.backupRun.TryLock() {
		httpapi.CodedProblem(w, 503, "BACKUP_BUSY", "Another backup operation is running. Please retry.")
		return
	}
	defer m.backupRun.Unlock()
	principal := routesapi.PrincipalOf(r)
	devices, err := m.devices(r.Context(), principal)
	if err != nil {
		backupFailure(w, err, "export_devices")
		return
	}
	unlock := m.lockBackupRead()
	if m.dataDirectory == "" {
		unlock()
		httpapi.Problem(w, 503, "The data directory is not available yet.")
		return
	}
	b, err := m.collectBackupContext(r.Context(), devices)
	directory := m.dataDirectory
	unlock()
	if err != nil {
		backupFailure(w, err, "export")
		return
	}
	b.Created = time.Now().UTC()
	file, err := backuptransfer.NewFile(directory)
	if err != nil {
		backupFailure(w, err, "export_open")
		return
	}
	keep := false
	defer func() {
		if !keep {
			backuptransfer.RemoveFile(file)
		}
	}()
	writer := gzip.NewWriter(file)
	writeErr := streamBackup(writer, b, backupLimit)
	if err := errors.Join(writeErr, writer.Close()); err != nil {
		backupFailure(w, err, "export_compress")
		return
	}
	info, err := file.Stat()
	if err != nil {
		backupFailure(w, err, "export_size")
		return
	}
	size := int(info.Size())
	w.Header().Set("Cache-Control", "no-store")
	if size <= backuptransfer.ChunkSize {
		chunk := make([]byte, size)
		if _, err := file.ReadAt(chunk, 0); err != nil {
			backupFailure(w, err, "export_read")
			return
		}
		httpapi.JSONResponse(w, backupPart{Data: chunk})
		return
	}
	id, err := m.backupDownloads.Start(routesapi.PrincipalOf(r), size, file, true)
	if err != nil {
		backupTransferProblem(w)
		return
	}
	keep = true
	httpapi.JSONResponse(w, backupPart{Transfer: id, Size: size})
}

func (m *module) previewBackup(w http.ResponseWriter, r *http.Request) { m.importBackup(w, r, false) }
func (m *module) restoreBackup(w http.ResponseWriter, r *http.Request) { m.importBackup(w, r, true) }

func decodeBackup(encoded string) (backupData, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(backuptransfer.ChunkSize) {
		return backupData{}, errBackupLimit
	}
	compressed := base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded))
	return readBackup(compressed)
}

func readBackup(compressed io.Reader) (backupData, error) {
	var b backupData
	reader, err := gzip.NewReader(compressed)
	if err != nil {
		return b, err
	}
	defer reader.Close()
	limited := &io.LimitedReader{R: reader, N: backupLimit + 1}
	decoder := json.NewDecoder(limited)
	err = decodeBackupDocument(decoder, &b)
	if err == nil {
		if trailing := decoder.Decode(new(any)); trailing != io.EOF {
			err = errors.New("invalid data after backup")
		}
	}
	if limited.N == 0 {
		return b, errBackupLimit
	}
	return b, err
}

func backupTransferProblem(w http.ResponseWriter) {
	httpapi.CodedProblem(w, http.StatusConflict, "BACKUP_TRANSFER", "The backup transfer is unavailable or has expired. Start the transfer again.")
}

func (m *module) transferBackup(w http.ResponseWriter, r *http.Request) { m.readTransferPart(w, r, "") }
func (m *module) beginBackupUpload(w http.ResponseWriter, r *http.Request) {
	m.readTransferPart(w, r, "begin")
}
func (m *module) appendBackupUpload(w http.ResponseWriter, r *http.Request) {
	m.readTransferPart(w, r, "append")
}
func (m *module) readBackupDownload(w http.ResponseWriter, r *http.Request) {
	m.readTransferPart(w, r, "download")
}

func (m *module) readTransferPart(w http.ResponseWriter, r *http.Request, mode string) {
	if !m.backupAccess(w, r) {
		return
	}
	var part backupPart
	valid := true
	if mode == "download" {
		part.Transfer = r.PathValue("transfer")
		var err error
		part.Offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
		valid = err == nil
	} else {
		valid = httpapi.DecodeJSON(w, r, routesapi.MaxModuleBody, &part)
		if mode == "append" {
			valid = valid && part.Transfer == ""
			part.Transfer = r.PathValue("transfer")
		}
	}
	begin := part.Size > 0 && part.Transfer == "" && len(part.Data) == 0 && part.Offset == 0
	appendPart := part.Size == 0 && part.Transfer != "" && len(part.Data) > 0
	download := part.Size == 0 && part.Transfer != "" && len(part.Data) == 0
	if !valid || part.Offset < 0 || part.Size < 0 || part.Size > backupCompressedLimit || len(part.Data) > backuptransfer.ChunkSize ||
		(mode == "begin" && !begin) || (mode == "append" && !appendPart) || (mode == "download" && !download) {
		httpapi.CodedProblem(w, http.StatusBadRequest, "BACKUP_INVALID", "Invalid backup transfer request.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	owner := routesapi.PrincipalOf(r)
	switch {
	case begin:
		m.writes.RLock()
		directory := m.dataDirectory
		m.writes.RUnlock()
		if directory == "" {
			httpapi.Problem(w, 503, "The data directory is not available yet.")
			return
		}
		file, err := backuptransfer.NewFile(directory)
		if err != nil {
			backupFailure(w, err, "upload_open")
			return
		}
		id, err := m.backupUploads.Start(owner, part.Size, file, false)
		if err != nil {
			backuptransfer.RemoveFile(file)
			backupTransferProblem(w)
			return
		}
		httpapi.JSONResponse(w, backupPart{Transfer: id})
	case appendPart:
		if err := m.backupUploads.Append(owner, part.Transfer, part.Offset, part.Data); err != nil {
			backupTransferProblem(w)
			return
		}
		httpapi.JSONResponse(w, map[string]int{"received": part.Offset + len(part.Data)})
	case download:
		chunk, err := m.backupDownloads.ReadChunk(owner, part.Transfer, part.Offset)
		if err != nil {
			backupTransferProblem(w)
			return
		}
		httpapi.JSONResponse(w, backupPart{Data: chunk})
	default:
		httpapi.CodedProblem(w, http.StatusBadRequest, "BACKUP_INVALID", "Invalid backup transfer request.")
	}
}

func (m *module) importBackup(w http.ResponseWriter, r *http.Request, apply bool) {
	if !m.backupAccess(w, r) {
		return
	}
	if !m.backupRun.TryLock() {
		httpapi.CodedProblem(w, 503, "BACKUP_BUSY", "Another backup operation is running. Please retry.")
		return
	}
	defer m.backupRun.Unlock()
	var request backupRequest
	if !httpapi.DecodeJSON(w, r, routesapi.MaxModuleBody, &request) || (request.Data == "") == (request.Upload == "") {
		httpapi.CodedProblem(w, 400, "BACKUP_INVALID", "Invalid Spoolman Connect backup file.")
		return
	}
	var backup backupData
	var err error
	if request.Upload != "" {
		err = m.backupUploads.Complete(routesapi.PrincipalOf(r), request.Upload, func(reader io.Reader) error {
			var decodeErr error
			backup, decodeErr = readBackup(reader)
			return decodeErr
		})
		if errors.Is(err, backuptransfer.ErrUnavailable) {
			backupTransferProblem(w)
			return
		}
	} else {
		backup, err = decodeBackup(request.Data)
	}
	if errors.Is(err, errBackupLimit) {
		backupFailure(w, err, "import")
		return
	}
	if err != nil || !validBackup(backup) {
		httpapi.CodedProblem(w, 400, "BACKUP_INVALID", "Invalid Spoolman Connect backup file.")
		return
	}
	principal := routesapi.PrincipalOf(r)
	m.writes.RLock()
	directory, s := m.dataDirectory, m.spool.Load()
	m.writes.RUnlock()
	if directory == "" {
		httpapi.Problem(w, 503, "The data directory is not available yet.")
		return
	}
	if s == nil || s.invalid {
		httpapi.CodedProblem(w, 409, "BACKUP_ENDPOINT", "Configure the Spoolman address first.")
		return
	}
	devices, err := m.devices(r.Context(), principal)
	if err != nil {
		backupFailure(w, err, "restore_devices")
		return
	}
	targets, affected, ok := backupTargets(s, backup, devices)
	if !ok {
		httpapi.CodedProblem(w, 409, "BACKUP_MATCH", "The printers and tools in the backup must match available printers and tools unambiguously.")
		return
	}
	for _, d := range affected {
		if !m.canOperate(r.Context(), principal, d.ID) {
			httpapi.CodedProblem(w, 403, "BACKUP_SCOPE", "You need permission to operate every printer affected by the restore.")
			return
		}
	}
	for _, d := range affected {
		var state string
		_ = json.Unmarshal(d.State["/state"], &state)
		if d.Connected && activeJobState(state) {
			httpapi.CodedProblem(w, 409, "BACKUP_PRINTING", "Wait for the active prints to finish.")
			return
		}
	}
	if apply {
		m.writes.Lock()
		defer m.writes.Unlock()
	} else {
		unlock := m.lockBackupRead()
		defer unlock()
	}
	// Target keys must still refer to the runtime checked above.
	if m.spool.Load() != s || m.dataDirectory != directory {
		httpapi.CodedProblem(w, 409, "BACKUP_CHANGED", "The data has changed. Review the restore preview again.")
		return
	}
	current, err := m.collectBackupContext(r.Context(), affected)
	if err != nil {
		backupFailure(w, err, "restore_current")
		return
	}
	records, preview, err := m.prepareRestore(backup, current, targets)
	if err != nil {
		httpapi.CodedProblem(w, 409, "BACKUP_MATCH", "The printers and tools in the backup must match unambiguously.")
		return
	}
	if !apply {
		httpapi.JSONResponse(w, preview)
		return
	}
	if request.Token != preview.Token {
		httpapi.CodedProblem(w, 409, "BACKUP_CHANGED", "The data has changed. Review the restore preview again.")
		return
	}
	if err := m.activateRestoreContext(r.Context(), backup, records); err != nil {
		backupFailure(w, err, "restore_save")
		return
	}
	if request.Upload != "" {
		m.backupUploads.Forget(routesapi.PrincipalOf(r), request.Upload)
	}
	log.Printf("Spoolman event=backup_restored records=%d matched=%d pending=%d", preview.Records, preview.Matched, preview.Pending)
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}

func (m *module) activateRestore(b backupData, assignments map[string]assignment) error {
	return m.activateRestoreContext(context.Background(), b, assignments)
}
func (m *module) activateRestoreContext(ctx context.Context, b backupData, assignments map[string]assignment) error {
	if m.database != nil {
		return m.activateDatabaseRestore(ctx, b, assignments)
	}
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
	if err := copyUntouchedBackupState(filepath.Join(m.dataFolder(), "assignments"), state, assignments); err != nil {
		return err
	}
	for key, a := range assignments {
		a.ConnectionID = m.spool.Load().connectionID
		if err := writeAssignment(state, key, a); err != nil {
			return err
		}
	}
	cfg := b.Preferences
	current := m.configured
	cfg.BackupEnabled, cfg.BackupFolder, cfg.BackupHours, cfg.BackupKeep =
		current.BackupEnabled, current.BackupFolder, current.BackupHours, current.BackupKeep
	if err := writeJSON(dir, preferencesFile, storedPreferences{SchemaVersion: dataSchemaVersion, Version: version, Values: cfg}); err != nil {
		return err
	}
	cfg.URL = current.URL
	s, policy, err := runtimeSettings(cfg, state)
	if err != nil {
		return err
	}
	previous := m.spool.Load()
	s.keySeed, s.connectionID = previous.keySeed, previous.connectionID
	if err := s.loadStatisticsGenerationContext(ctx); err != nil {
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

// Keep two previous completed restores alongside the active one. Cleanup only
// runs at startup, before any runtime can hold a snapshot of a previous store.
func pruneRestoreDirectories(directory, active string) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return err
	}
	type restore struct {
		name    string
		version int64
	}
	var old []restore
	for _, entry := range entries {
		name := entry.Name()
		if name == active || !entry.IsDir() || !restoreDirectory.MatchString(name) {
			continue
		}
		versionText := strings.TrimPrefix(name, "restore-")
		version, err := strconv.ParseInt(versionText, 10, 64)
		if err != nil {
			continue
		}
		raw, err := root.ReadFile(filepath.Join(name, preferencesFile))
		if err != nil {
			continue
		}
		var prefs storedPreferences
		if json.Unmarshal(raw, &prefs) != nil || prefs.Version != versionText {
			continue
		}
		info, err := root.Lstat(filepath.Join(name, "assignments"))
		if err == nil && info.IsDir() {
			old = append(old, restore{name, version})
		}
	}
	slices.SortFunc(old, func(a, b restore) int { return cmp.Compare(b.version, a.version) })
	for _, entry := range old[min(2, len(old)):] {
		if err := root.RemoveAll(entry.name); err != nil {
			return err
		}
	}
	return nil
}

func backupFailure(w http.ResponseWriter, err error, stage string) {
	logFailure("backup_failed", err, "stage=%s", stage)
	if errors.Is(err, errBackupLimit) {
		httpapi.CodedProblem(w, http.StatusRequestEntityTooLarge, "BACKUP_LIMIT", "The backup exceeds the 64 MiB archive limit.")
		return
	}
	httpapi.Problem(w, 503, "The backup could not be processed.")
}

func validBackupPreferences(cfg settings) bool {
	return (cfg.BackupHours == 0 || cfg.BackupHours >= 1 && cfg.BackupHours <= 720) &&
		(cfg.BackupKeep == 0 || cfg.BackupKeep >= 1 && cfg.BackupKeep <= 100) &&
		cfg.BackupFolder == ""
}

func openBackupRoot(root string) (*os.Root, error) {
	base, err := os.OpenRoot(root)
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
		m.backupUploads.Expire(now)
		m.backupDownloads.Expire(now)
		if err := m.automaticBackup(ctx, now.UTC()); err != nil {
			logFailure("backup_failed", err, "stage=automatic")
		}
	}
}

func (m *module) automaticBackup(ctx context.Context, now time.Time) error {
	if !m.backupRun.TryLock() {
		return nil
	}
	defer m.backupRun.Unlock()
	m.writes.RLock()
	config, directory, version := m.configured, m.dataDirectory, m.preferenceVersion
	m.writes.RUnlock()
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
	root, err := openBackupRoot(directory)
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
		if !automaticBackupName.MatchString(entry.Name()) {
			if backupTempName.MatchString(entry.Name()) {
				regular, err := jsonstore.RegularFile(entry)
				if err == nil && regular {
					err = root.Remove(entry.Name())
				}
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					logFailure("backup_temp_cleanup_failed", err, "")
				}
			}
			continue
		}
		info, err := entry.Info()
		if err == nil && info.Mode().IsRegular() {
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
			return m.verifiedBackup.prune(root, backups, past, keep)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	devices, err := m.devices(ctx, "")
	if err != nil {
		return err
	}
	unlock := m.lockBackupRead()
	if m.configured != config || m.dataDirectory != directory || m.preferenceVersion != version {
		unlock()
		return nil
	}
	b, err := m.collectBackupContext(ctx, devices)
	unlock()
	if err != nil {
		return err
	}
	b.Created = now
	if err := writeAutomaticBackup(root, name, b, backupLimit); err != nil {
		return err
	}
	m.verifiedBackup.remember(root, name)
	backups = slices.Insert(backups, past, name)
	log.Printf("Spoolman event=automatic_backup_saved records=%d keep=%d", len(b.Assignments), keep)
	return m.verifiedBackup.prune(root, backups, past+1, keep)
}

func (v *backupVerification) prune(root *os.Root, backups []string, past, keep int) error {
	if len(backups) <= keep {
		return nil
	}
	// Prefer a recent backup on the corrected clock over backups dated in the future.
	backups = append(slices.Clone(backups[past:]), backups[:past]...)
	backups = slices.DeleteFunc(backups, func(name string) bool { return !v.valid(root, name) })
	for _, name := range backups[:max(0, len(backups)-keep)] {
		if err := root.Remove(name); err != nil {
			return err
		}
		delete(v.files, name)
	}
	return nil
}

type backupVerification struct {
	directory string
	files     map[string]os.FileInfo
}

func (v *backupVerification) remember(root *os.Root, name string) {
	if v.directory != root.Name() || v.files == nil {
		v.directory, v.files = root.Name(), make(map[string]os.FileInfo)
	}
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() {
		v.files[name] = info
	}
}

func (v *backupVerification) valid(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if previous := v.files[name]; v.directory == root.Name() && previous != nil &&
		previous.Size() == info.Size() && previous.ModTime().Equal(info.ModTime()) && os.SameFile(previous, info) {
		return true
	}
	if !isAutomaticBackup(root, name) {
		return false
	}
	v.remember(root, name)
	return true
}

var backupTempName = regexp.MustCompile(`^\.backup-write-[A-Z2-7]{26}$`)

// Publish only complete automatic backups in the module's private directory.
func writeAutomaticBackup(root *os.Root, name string, backup backupData, limit int) error {
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	file, temporary, err := createTempAt(root, ".backup-write-")
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if err = streamBackup(file, backup, limit); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// The guarded directory belongs to the module. Go's handle-relative
		// rename can fail on Windows even for two names in the same root.
		held, err := root.Stat(".")
		if err != nil {
			return err
		}
		current, err := os.Lstat(root.Name())
		if err != nil || !os.SameFile(held, current) {
			return errors.New("backup directory changed")
		}
		return os.Rename(filepath.Join(root.Name(), temporary), filepath.Join(root.Name(), name))
	}
	return root.Rename(temporary, name)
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
	return decoder.Decode(&header) == nil && decoder.Decode(new(any)) == io.EOF && header.Format == 1 &&
		name == "spoolman-connect-"+header.Created.UTC().Format("20060102T150405.000000000Z")+".json"
}

func (m *module) activateDatabaseRestore(ctx context.Context, b backupData, assignments map[string]assignment) error {
	version := nextPreferenceVersion(m.preferenceVersion)
	cfg := b.Preferences
	current := m.configured
	cfg.BackupEnabled, cfg.BackupFolder, cfg.BackupHours, cfg.BackupKeep =
		current.BackupEnabled, current.BackupFolder, current.BackupHours, current.BackupKeep
	raw, err := json.Marshal(storedPreferences{SchemaVersion: dataSchemaVersion, Version: version, Values: cfg})
	if err != nil {
		return err
	}
	previous := m.spool.Load()
	cfg.URL = current.URL
	s, policy, err := runtimeSettings(cfg, previous.directory)
	if err != nil {
		return err
	}
	s.database, s.keySeed, s.connectionID = m.database, previous.keySeed, previous.connectionID
	s.statsGeneration.Store(previous.statsGeneration.Load())
	if err := m.database.Update(ctx, func(tx *storage.Write) error {
		for key, a := range assignments {
			a.ConnectionID = s.connectionID
			if err := saveDatabasePosition(tx, key, a); err != nil {
				return err
			}
		}
		return tx.SetMetadata(preferencesFile, string(raw))
	}); err != nil {
		return err
	}
	m.preferenceVersion = version
	m.publishSettings(cfg, s, policy)
	return nil
}
