package lab

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const region = "us-east-1"
const account = "000000000000"

type Object struct {
	Data        []byte
	ContentType string
	ETag        string
	Modified    time.Time
}

type Message struct {
	ID        string
	Body      string
	Receipt   string
	VisibleAt int64
	Received  int
}

type Queue struct {
	Name       string
	Visibility int
	Messages   []*Message
}

type Topic struct {
	Name          string
	Subscriptions map[string]string
}

type Table struct {
	Name       string
	Schema     []Key
	Attributes map[string]string
	Items      map[string]map[string]any
}

type Key struct {
	Name string `json:"AttributeName"`
	Type string `json:"KeyType"`
}

type State struct {
	Version    int
	Buckets    map[string]map[string]Object
	Queues     map[string]*Queue
	Topics     map[string]*Topic
	Tables     map[string]*Table
	Resources  map[string]map[string]map[string]any
	Events     []map[string]any
	Clouds     map[string]*CloudState  `json:",omitempty"`
	Clusters   map[string]*KubeCluster `json:",omitempty"`
	GuidedLabs map[string]*GuidedLab   `json:",omitempty"`
	trace      *[]plannedOperation
	traceDepth int
}

type Store struct {
	mu   sync.Mutex
	path string
	data State
}

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

func invalid(message string) error { return &APIError{"InvalidParameterValue", message, 400} }
func missing(kind, name string) error {
	return &APIError{"ResourceNotFoundException", kind + " does not exist: " + name, 404}
}

func emptyState() State {
	return State{
		Version: 1, Buckets: map[string]map[string]Object{}, Queues: map[string]*Queue{},
		Topics: map[string]*Topic{}, Tables: map[string]*Table{},
		Resources: map[string]map[string]map[string]any{}, Events: []map[string]any{},
	}
}

func Open(path string) (*Store, error) {
	s := &Store{path: path, data: emptyState()}
	b, err := os.ReadFile(path)
	if err == nil {
		if err = json.Unmarshal(b, &s.data); err != nil {
			return nil, fmt.Errorf("corrupt state %s: %w", path, err)
		}
		if s.data.Version != 1 || s.data.Buckets == nil || s.data.Queues == nil ||
			s.data.Topics == nil || s.data.Tables == nil || s.data.Resources == nil {
			return nil, fmt.Errorf("invalid state format: %s", path)
		}
		// Visibility timeouts survive restarts; receipts remain valid until redelivery.
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// Each operation commits a private snapshot only after its atomic disk write succeeds.
func (s *Store) transaction(fn func(*State) (any, error)) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.data)
	if err != nil {
		return nil, err
	}
	var next State
	if err = json.Unmarshal(raw, &next); err != nil {
		return nil, err
	}
	out, err := fn(&next)
	if err != nil {
		return nil, err
	}
	updated, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if string(raw) != string(updated) {
		if err = s.persist(updated); err != nil {
			return nil, fmt.Errorf("could not save state: %w", err)
		}
		s.data = next
	}
	return out, nil
}

func (s *Store) persist(data []byte) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), s.path)
}

func (s *Store) Snapshot() (any, error) {
	return s.transaction(func(st *State) (any, error) { return st, nil })
}
