package idb

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"
)

var ErrQuota = errors.New("IndexedDB quota exceeded")

const (
	MaxMessage      = 2 << 20
	MaxOrigin       = 16 << 20
	MaxDatabases    = 32
	MaxStores       = 128
	MaxIndexes      = 64
	MaxRecords      = 16384
	MaxTransactions = 16
	MaxConnections  = 64
	MaxCursors      = 64
	MaxLifetime     = 30 * time.Second
	MaxPending      = 16 << 20
)

type Index struct {
	Name                         string
	KeyPath                      []string
	Compound, Unique, MultiEntry bool
}
type Schema struct {
	Name                    string
	KeyPath                 []string
	Compound, AutoIncrement bool
	Indexes                 map[string]Index
}
type Record struct {
	Key     Key
	Value   []byte
	Indexes map[string][]Key
}
type Store struct {
	Schema  Schema
	Next    uint64
	Records map[string]Record
}
type Database struct {
	Version uint64
	Stores  map[string]*Store
}
type Request struct {
	Op, Name, Store, Index, Mode, Direction  string
	Version, Connection, Transaction, Cursor uint64
	Scope                                    []string
	Handles                                  []uint64
	Schema                                   Schema
	Definition                               Index
	Key, Primary                             *Key
	KeysOnly, HasIndex                       bool
	Range                                    Range
	Record                                   Record
	Count                                    int
}
type Result struct {
	Error                                    string
	Blocked, Upgrade                         bool
	Version, Connection, Transaction, Cursor uint64
	Schema                                   map[string]Schema
	Databases                                map[string]uint64
	Changes                                  map[uint64]uint64
	Closed                                   []uint64
	Key                                      *Key
	Rows                                     []Row
	Count                                    int
}
type Row struct {
	Key, Primary Key
	Value        []byte
}
type connection struct {
	owner    uint64
	name     string
	change   *uint64
	waiting  time.Time
	notified uint64
}
type transaction struct {
	connection uint64
	mode       string
	scope      map[string]bool
	db         *Database
	cursors    map[uint64]*cursor
	expires    time.Time
	pending    int
}
type cursor struct {
	store, index, direction string
	range_                  Range
	last                    *Row
}

type Manager struct {
	mu           sync.Mutex
	next         uint64
	databases    map[string]*Database
	connections  map[uint64]*connection
	transactions map[uint64]*transaction
	save         func(name string, old, next *Database) error
}

func New() *Manager {
	return &Manager{databases: map[string]*Database{}, connections: map[uint64]*connection{}, transactions: map[uint64]*transaction{}}
}
func (m *Manager) id() uint64    { m.next++; return m.next }
func failure(name string) Result { return Result{Error: name} }

func (m *Manager) Do(owner uint64, r Request) Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire()
	if len(r.Name) > 1024 || len(r.Store) > 1024 || len(r.Index) > 1024 || len(r.Scope) > MaxStores || len(r.Handles) > MaxConnections {
		return failure("DataError")
	}
	switch r.Op {
	case "databases":
		out := Result{Databases: map[string]uint64{}}
		for name, d := range m.databases {
			out.Databases[name] = d.Version
		}
		return out
	case "poll":
		out := Result{Changes: map[uint64]uint64{}}
		for _, id := range r.Handles {
			if c := m.connections[id]; c == nil || c.owner != owner {
				out.Closed = append(out.Closed, id)
			}
		}
		for id, c := range m.connections {
			if c.owner == owner && c.change != nil {
				out.Changes[id] = *c.change
				c.change = nil
			}
		}
		return out
	case "open", "deleteDatabase":
		return m.open(owner, r)
	}
	c := m.connections[r.Connection]
	if c == nil || c.owner != owner {
		return failure("InvalidStateError")
	}
	if r.Op == "close" {
		m.close(r.Connection)
		return Result{}
	}
	if r.Op == "begin" {
		return m.begin(r)
	}
	t := m.transactions[r.Transaction]
	if t == nil || t.connection != r.Connection {
		return failure("TransactionInactiveError")
	}
	switch r.Op {
	case "abort":
		m.end(r.Transaction)
		return Result{}
	case "commit":
		defer m.end(r.Transaction)
		if t.mode == "readonly" {
			return Result{}
		}
		next := t.db
		old := m.databases[c.name]
		if t.mode != "versionchange" {
			next = copyDB(old)
			for name := range t.scope {
				next.Stores[name] = t.db.Stores[name]
			}
		}
		return m.commit(c.name, next)
	}
	if r.Op == "put" || r.Op == "add" || r.Op == "createStore" || r.Op == "createIndex" {
		data, err := json.Marshal(r)
		if err != nil || len(data) > MaxMessage {
			return failure("QuotaExceededError")
		}
		total := len(data)
		for _, active := range m.transactions {
			total += active.pending
		}
		if total > MaxPending {
			return failure("QuotaExceededError")
		}
		t.pending += len(data)
	}
	return t.perform(r, m)
}

func (m *Manager) open(owner uint64, r Request) Result {
	name := r.Name
	d := m.databases[name]
	var old uint64
	if d != nil {
		old = d.Version
	}
	version := r.Version
	if version == 0 {
		version = max(1, old)
	}
	if r.Op == "deleteDatabase" {
		version = 0
	} else if version < old {
		return failure("VersionError")
	}
	for _, t := range m.transactions {
		if t.mode == "versionchange" && m.connections[t.connection].name == name {
			return Result{Blocked: true, Version: old}
		}
	}
	if version != old {
		blocked := false
		for _, c := range m.connections {
			if c.name == name {
				if c.waiting.IsZero() || c.notified != version {
					c.change = &version
					c.notified = version
					if c.waiting.IsZero() {
						c.waiting = time.Now()
					}
				}
				blocked = true
			}
		}
		if blocked {
			return Result{Blocked: true, Version: old}
		}
	}
	if r.Op == "deleteDatabase" {
		if d != nil {
			if res := m.commit(name, nil); res.Error != "" {
				return res
			}
		}
		return Result{Version: old}
	}
	if len(m.connections) >= MaxConnections || d == nil && len(m.databases) >= MaxDatabases {
		return failure("QuotaExceededError")
	}
	id := m.id()
	m.connections[id] = &connection{owner: owner, name: name}
	out := Result{Connection: id, Version: old}
	if version != old {
		if len(m.transactions) >= MaxTransactions {
			delete(m.connections, id)
			return failure("QuotaExceededError")
		}
		next := copyDB(d)
		next.Version = version
		out.Upgrade = true
		out.Transaction = m.id()
		m.transactions[out.Transaction] = &transaction{connection: id, mode: "versionchange", db: next, expires: time.Now().Add(MaxLifetime)}
		d = next
	}
	out.Schema = schema(d)
	return out
}

func schema(d *Database) map[string]Schema {
	out := map[string]Schema{}
	for name, s := range d.Stores {
		out[name] = s.Schema
	}
	return out
}
func copyDB(d *Database) *Database {
	next := &Database{Stores: map[string]*Store{}}
	if d != nil {
		next.Version = d.Version
		for name, s := range d.Stores {
			next.Stores[name] = s
		}
	}
	return next
}

func (m *Manager) begin(r Request) Result {
	c := m.connections[r.Connection]
	d := m.databases[c.name]
	if d == nil || len(r.Scope) == 0 || r.Mode != "readonly" && r.Mode != "readwrite" {
		return failure("InvalidStateError")
	}
	scope := map[string]bool{}
	for _, name := range r.Scope {
		if d.Stores[name] == nil {
			return failure("NotFoundError")
		}
		scope[name] = true
	}
	for _, t := range m.transactions {
		if m.connections[t.connection].name != c.name {
			continue
		}
		if t.mode == "versionchange" {
			return Result{Blocked: true}
		}
		if r.Mode == "readonly" && t.mode == "readonly" {
			continue
		}
		for name := range scope {
			if t.scope[name] {
				return Result{Blocked: true}
			}
		}
	}
	if len(m.transactions) >= MaxTransactions {
		return failure("QuotaExceededError")
	}
	id := m.id()
	m.transactions[id] = &transaction{connection: r.Connection, mode: r.Mode, scope: scope, db: copyDB(d), expires: time.Now().Add(MaxLifetime)}
	return Result{Transaction: id}
}

func (m *Manager) commit(name string, next *Database) Result {
	old := m.databases[name]
	size := 0
	for n, d := range m.databases {
		if n != name {
			size += d.size()
		}
	}
	if next != nil {
		size += next.size()
	}
	if next != nil && old == nil && len(m.databases) >= MaxDatabases {
		return failure("QuotaExceededError")
	}
	if size > MaxOrigin {
		return failure("QuotaExceededError")
	}
	if m.save != nil && m.save(name, old, next) != nil {
		return failure("UnknownError")
	}
	if next == nil {
		delete(m.databases, name)
	} else {
		m.databases[name] = next
	}
	return Result{}
}

func (d *Database) size() int {
	size := 0
	for _, s := range d.Stores {
		b, _ := json.Marshal(s.Schema)
		size += len(b) + 64
		for k, v := range s.Records {
			b, _ := json.Marshal(v.Indexes)
			size += len(k) + len(v.Value) + len(b) + 64
		}
	}
	return size
}

func (m *Manager) end(id uint64) {
	t := m.transactions[id]
	delete(m.transactions, id)
	if t.mode == "versionchange" && m.databases[m.connections[t.connection].name] != t.db {
		delete(m.connections, t.connection)
	}
}
func (m *Manager) close(id uint64) {
	for n, t := range m.transactions {
		if t.connection == id {
			delete(m.transactions, n)
		}
	}
	delete(m.connections, id)
}
func (m *Manager) Close(owner uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, c := range m.connections {
		if c.owner == owner {
			m.close(id)
		}
	}
}
func (m *Manager) expire() {
	for id, c := range m.connections {
		if !c.waiting.IsZero() && time.Since(c.waiting) >= MaxLifetime {
			m.close(id)
		}
	}
	for id, t := range m.transactions {
		if time.Now().After(t.expires) {
			m.end(id)
		}
	}
}
func (m *Manager) Idle() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire()
	return len(m.connections) == 0
}

func (t *transaction) perform(r Request, m *Manager) Result {
	if t.mode != "versionchange" && !t.scope[r.Store] {
		return failure("NotFoundError")
	}
	if r.Op == "createStore" || r.Op == "deleteStore" || r.Op == "createIndex" || r.Op == "deleteIndex" {
		if t.mode != "versionchange" {
			return failure("InvalidStateError")
		}
		previous := t.db
		t.db = copyDB(previous)
		result := t.alter(r)
		if result.Error != "" || t.db.size() > MaxOrigin {
			t.db = previous
			if result.Error == "" {
				return failure("QuotaExceededError")
			}
		}
		return result
	}
	s := t.db.Stores[r.Store]
	if s == nil {
		return failure("NotFoundError")
	}
	if r.Index != "" || r.HasIndex {
		if _, ok := s.Schema.Indexes[r.Index]; !ok {
			return failure("NotFoundError")
		}
	}
	if !r.Range.valid() {
		return failure("DataError")
	}
	switch r.Op {
	case "put", "add", "clear", "delete":
		if t.mode == "readonly" {
			return failure("ReadOnlyError")
		}
		if r.Op == "put" || r.Op == "add" {
			return t.put(s, r)
		}
		next := s.copy()
		for k, v := range next.Records {
			if r.Op == "clear" || r.Range.Contains(v.Key) {
				delete(next.Records, k)
			}
		}
		t.db.Stores[r.Store] = next
		return Result{}
	case "get", "getAll", "count", "cursor", "continue":
		return t.query(s, r, m)
	}
	return failure("InvalidStateError")
}

func (s *Store) copy() *Store {
	next := &Store{Schema: s.Schema, Next: s.Next, Records: map[string]Record{}}
	for k, v := range s.Records {
		next.Records[k] = v
	}
	return next
}

func (t *transaction) alter(r Request) Result {
	s := t.db.Stores[r.Store]
	switch r.Op {
	case "createStore":
		if s != nil {
			return failure("ConstraintError")
		}
		if len(t.db.Stores) >= MaxStores {
			return failure("QuotaExceededError")
		}
		if len(r.Schema.KeyPath) > 128 || len(r.Schema.KeyPath) > 1 && !r.Schema.Compound {
			return failure("DataError")
		}
		r.Schema.Name = r.Store
		r.Schema.Indexes = map[string]Index{}
		t.db.Stores[r.Store] = &Store{Schema: r.Schema, Next: 1, Records: map[string]Record{}}
	case "deleteStore":
		if s == nil {
			return failure("NotFoundError")
		}
		delete(t.db.Stores, r.Store)
	case "createIndex", "deleteIndex":
		if s == nil {
			return failure("NotFoundError")
		}
		next := s.copy()
		next.Schema.Indexes = map[string]Index{}
		for k, v := range s.Schema.Indexes {
			next.Schema.Indexes[k] = v
		}
		_, exists := s.Schema.Indexes[r.Index]
		if r.Op == "createIndex" {
			if exists {
				return failure("ConstraintError")
			}
			if len(s.Schema.Indexes) >= MaxIndexes {
				return failure("QuotaExceededError")
			}
			if len(r.Definition.KeyPath) > 128 || r.Definition.Compound && r.Definition.MultiEntry {
				return failure("DataError")
			}
			r.Definition.Name = r.Index
			next.Schema.Indexes[r.Index] = r.Definition
		} else {
			if !exists {
				return failure("NotFoundError")
			}
			delete(next.Schema.Indexes, r.Index)
			for k, v := range next.Records {
				indexes := map[string][]Key{}
				for name, keys := range v.Indexes {
					if name != r.Index {
						indexes[name] = keys
					}
				}
				v.Indexes = indexes
				next.Records[k] = v
			}
		}
		t.db.Stores[r.Store] = next
	}
	return Result{}
}

func (t *transaction) put(s *Store, r Request) Result {
	v := r.Record
	if len(v.Value) > MaxMessage || len(v.Indexes) > MaxIndexes {
		return failure("QuotaExceededError")
	}
	next := s.copy()
	if r.Key == nil {
		if !s.Schema.AutoIncrement {
			return failure("DataError")
		}
		if s.Next > 1<<53 {
			return failure("ConstraintError")
		}
		r.Key = &Key{Kind: Number, Text: strconv.FormatUint(s.Next, 10)}
	}
	if !r.Key.Valid() {
		return failure("DataError")
	}
	v.Key = *r.Key
	id := v.Key.id()
	if _, ok := s.Records[id]; ok && r.Op == "add" {
		return failure("ConstraintError")
	}
	if s.Schema.AutoIncrement && v.Key.Kind == Number && v.Key.number() >= float64(s.Next) {
		next.Next = uint64(math.Min(1<<53, math.Floor(v.Key.number()))) + 1
	}
	for name, keys := range v.Indexes {
		idx, ok := s.Schema.Indexes[name]
		if !ok || len(keys) > 1024 || len(keys) > 1 && !idx.MultiEntry {
			return failure("DataError")
		}
		for i := range keys {
			if !keys[i].Valid() {
				return failure("DataError")
			}
		}
		slices.SortFunc(keys, Compare)
		v.Indexes[name] = slices.CompactFunc(keys, func(a, b Key) bool { return Compare(a, b) == 0 })
		if idx.Unique {
			for other, record := range s.Records {
				if other == id {
					continue
				}
				for _, k := range record.Indexes[name] {
					if _, ok := slices.BinarySearchFunc(keys, k, Compare); ok {
						return failure("ConstraintError")
					}
				}
			}
		}
	}
	next.Records[id] = v
	t.db.Stores[r.Store] = next
	if len(next.Records) > MaxRecords || t.db.size() > MaxOrigin {
		t.db.Stores[r.Store] = s
		return failure("QuotaExceededError")
	}
	return Result{Key: r.Key}
}
