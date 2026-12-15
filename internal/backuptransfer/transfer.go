package backuptransfer

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/jsonstore"
)

// Connect base64-encodes the HTTP body again inside the 1 MiB wire frame.
const ChunkSize = 512 << 10
const ttl = 15 * time.Minute

var ErrUnavailable = errors.New("backup transfer unavailable")
var tempName = regexp.MustCompile("^\\.backup-transfer-[0-9]+$")

type transfer struct {
	id       string
	until    time.Time
	size     int
	received int
	file     *os.File
}

// Store keeps at most two short-lived, owner-scoped transfers in private files.
type Store struct {
	mu      sync.Mutex
	entries map[string]transfer
}

func NewFile(directory string) (*os.File, error) {
	return os.CreateTemp(directory, ".backup-transfer-*")
}

func RemoveFile(file *os.File) {
	_ = file.Close()
	_ = os.Remove(file.Name())
}

func Cleanup(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !tempName.MatchString(entry.Name()) {
			continue
		}
		regular, err := jsonstore.RegularFile(entry)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if regular {
			if err := os.Remove(filepath.Join(directory, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// Start takes ownership of file on success. A download starts complete.
func (s *Store) Start(owner string, size int, file *os.File, complete bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.expire(now)
	if existing, exists := s.entries[owner]; exists {
		RemoveFile(existing.file)
	} else if len(s.entries) >= 2 {
		return "", ErrUnavailable
	}
	if s.entries == nil {
		s.entries = make(map[string]transfer)
	}
	id := rand.Text()
	entry := transfer{id: id, until: now.Add(ttl), size: size, file: file}
	if complete {
		entry.received = size
	}
	s.entries[owner] = entry
	return id, nil
}

func (s *Store) Expire(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
}

func (s *Store) expire(now time.Time) {
	for owner, entry := range s.entries {
		if !now.Before(entry.until) {
			RemoveFile(entry.file)
			delete(s.entries, owner)
		}
	}
}

func (s *Store) ReadChunk(owner, id string, offset int) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, err := s.lookup(owner, id)
	if err != nil || offset < 0 || offset >= entry.received {
		return nil, ErrUnavailable
	}
	data := make([]byte, min(ChunkSize, entry.received-offset))
	_, err = entry.file.ReadAt(data, int64(offset))
	return data, err
}

func (s *Store) Append(owner, id string, offset int, chunk []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, err := s.lookup(owner, id)
	if err != nil || offset != entry.received || len(chunk) == 0 || len(chunk) > entry.size-offset {
		return ErrUnavailable
	}
	if _, err := entry.file.WriteAt(chunk, int64(offset)); err != nil {
		return err
	}
	entry.received += len(chunk)
	s.entries[owner] = entry
	return nil
}

func (s *Store) Complete(owner, id string, read func(io.Reader) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, err := s.lookup(owner, id)
	if err != nil || entry.received != entry.size {
		return ErrUnavailable
	}
	return read(io.NewSectionReader(entry.file, 0, int64(entry.size)))
}

func (s *Store) Forget(owner, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.entries[owner]; ok && entry.id == id {
		RemoveFile(entry.file)
		delete(s.entries, owner)
	}
}

func (s *Store) lookup(owner, id string) (transfer, error) {
	entry, exists := s.entries[owner]
	if !exists || entry.id != id || !time.Now().Before(entry.until) {
		return transfer{}, ErrUnavailable
	}
	return entry, nil
}
