package kv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// item is a record of the test collection.
type item struct {
	ID      uint64
	Project uint32
	Level   byte
	Trace   string
	Name    string
}

type testStore struct {
	db    *DB
	items *Collection[item]
}

func defineItems(schema *Schema) *Collection[item] {
	return Define(schema, Definition[item]{
		Name: "item",
		Key:  func(record item) Key { return K(U64(record.ID)) },
		Indexes: []Index[item]{
			{Name: "project", Key: func(record item) Key { return K(U32(record.Project), U8(record.Level), U64(record.ID)) }},
			{Name: "trace", Key: func(record item) Key { return KIf(record.Trace != "", Text(record.Trace), U64(record.ID)) }},
			{Name: "name", Key: func(record item) Key { return KIf(record.Name != "", Text(record.Name)) }, Unique: true},
		},
		Counter: func(record item) Key { return K(Text("item"), U8(record.Level)) },
	})
}

func openStore(t *testing.T, engine Engine) testStore {
	t.Helper()

	schema := NewSchema()
	items := defineItems(schema)
	db, err := OpenDB(engine, schema)

	if err != nil {
		t.Fatal(err)
	}

	return testStore{db: db, items: items}
}

// compact compacts the items and takes off Stale what was stale when it started.
func (store testStore) compact() error {
	mark := store.items.StaleMark(store.db)

	if err := store.db.CompactRange(store.items.KeyRange()); err != nil {
		return err
	}

	_, err := store.items.TakeStale(store.db, mark)

	return err
}

func newStore(t *testing.T) testStore {
	t.Helper()

	store := openStore(t, newMemoryEngine())
	t.Cleanup(func() { _ = store.db.Close() })

	return store
}

func (store testStore) insert(t *testing.T, records ...item) {
	t.Helper()

	err := store.db.Update(false, func(batch *Batch) error {
		for _, record := range records {
			if err := store.items.Insert(batch, record); err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

func (store testStore) check(t *testing.T) {
	t.Helper()

	if problems, err := store.items.Check(store.db); err != nil || len(problems) > 0 {
		t.Fatalf("check: %v %v", problems, err)
	}
}

func ids(records []item) []uint64 {
	var result []uint64

	for _, record := range records {
		result = append(result, record.ID)
	}

	return result
}

// Parts sort the way their values do, a text never matches a longer one,
// and keys decode back to their parts.
func TestKeys(t *testing.T) {
	ordered := []Key{
		K(Text("a")), K(Text("a\x00")), K(Text("a\x00b")), K(Text("ab")), K(Text("b")),
	}

	for index := 1; index < len(ordered); index++ {
		if bytes.Compare(ordered[index-1], ordered[index]) >= 0 {
			t.Errorf("%q sorts after %q", ordered[index-1], ordered[index])
		}
	}

	if bytes.HasPrefix(K(Text("ab")), K(Text("a"))) {
		t.Error("a text key is a prefix of a longer text")
	}

	if bytes.Compare(K(U32(255)), K(U32(256))) >= 0 || bytes.Compare(K(U64(1<<40)), K(U64(1<<41))) >= 0 {
		t.Error("numbers do not sort by value")
	}

	key := K(Text("x\x00y"), U8(3), U64(1<<60))
	decoder := Decode(key, 0)

	if decoder.Text() != "x\x00y" || decoder.U8() != 3 || decoder.U64() != 1<<60 {
		t.Fatalf("decode %x", key)
	}

	if decoder := Decode(K(U8(1)), 0); decoder.U64() != 0 || decoder.U8() != 0 {
		t.Error("a short key decodes")
	}
}

// A prefix that is another one's prefix would mix their keys: registering
// it stops the program.
func TestSchemaRefusesOverlaps(t *testing.T) {
	refused := func(name string, register func(schema *Schema)) {
		t.Helper()

		defer func() {
			if recover() == nil {
				t.Errorf("%s: no panic", name)
			}
		}()

		schema := NewSchema()
		defineItems(schema)
		register(schema)
	}

	refused("same collection", func(schema *Schema) { defineItems(schema) })
	refused("prefix of an index", func(schema *Schema) { schema.Reserve("item.project") })
	refused("separator in a name", func(schema *Schema) { schema.Reserve("a/b") })

	schema := NewSchema()
	defineItems(schema)
	schema.Reserve("items") // "items/" and "item/" do not overlap
}

// Records are found through every index, newest first, within bounds, and
// a filter checks the records the walk reads.
func TestQueries(t *testing.T) {
	store := newStore(t)

	for id := uint64(1); id <= 9; id++ {
		store.insert(t, item{ID: id, Project: uint32(1 + id%2), Level: byte(id % 3), Trace: fmt.Sprintf("trace-%d", id%3), Name: fmt.Sprintf("name-%d", id)})
	}

	store.check(t)

	for name, test := range map[string]struct {
		query Query[item]
		want  []uint64
	}{
		"primary":                  {store.items.Primary(), []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9}},
		"primary newest, 3":        {store.items.Primary().Newest().Limit(3), []uint64{9, 8, 7}},
		"primary from 4 before 7":  {store.items.Primary().From(U64(4)).Before(U64(7)), []uint64{4, 5, 6}},
		"project 2, level 1":       {store.items.By("project", U32(2), U8(1)), []uint64{1, 7}},
		"project 1 newest":         {store.items.By("project", U32(1)).Newest(), []uint64{8, 2, 4, 6}}, // by level, then ID
		"trace, newest, before 7":  {store.items.By("trace", Text("trace-1")).Newest().Before(U64(7)), []uint64{4, 1}},
		"where odd, newest, 2":     {store.items.Primary().Newest().Where(func(record item) bool { return record.ID%2 == 1 }).Limit(2), []uint64{9, 7}},
		"prefix of nothing stored": {store.items.By("project", U32(9)), nil},
	} {
		records, err := test.query.All(store.db)

		if err != nil || !slices.Equal(ids(records), test.want) {
			t.Errorf("%s: %v (%v), want %v", name, ids(records), err, test.want)
		}
	}

	if count, more, err := store.items.By("project", U32(1)).Count(store.db, 3); count != 3 || !more || err != nil {
		t.Errorf("count up to 3: %d %v %v", count, more, err)
	}

	projectTwo := store.items.Primary().Raw(func(value []byte) bool { return bytes.Contains(value, []byte(`"Project":2,`)) })

	if records, _ := projectTwo.All(store.db); len(records) == 0 {
		t.Fatal("raw: no record of project 2")
	} else if count, _, err := projectTwo.Count(store.db, 0); count != len(records) || err != nil {
		t.Errorf("count with raw: %d (%v), want %d", count, err, len(records))
	}

	// Keyed decides on the record's key before reading it, on an index too.
	four := func(key Key) bool { return Decode(key, 0).U64() == 4 }

	if records, err := store.items.By("project", U32(1)).Keyed(four).All(store.db); err != nil || len(records) != 1 || records[0].ID != 4 {
		t.Errorf("keyed walk: %+v %v", records, err)
	}

	if count, _, err := store.items.By("project", U32(1)).Keyed(four).Count(store.db, 0); count != 1 || err != nil {
		t.Errorf("count with keyed: %d %v", count, err)
	}

	ended, cancel := context.WithCancel(context.Background())
	cancel()

	if records, err := store.items.Primary().WithContext(ended).All(store.db); len(records) != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("walk after its context ended: %d records, %v", len(records), err)
	}

	if found, err := store.items.GetBy(store.db, "name", K(Text("name-5"))); err != nil || found.ID != 5 {
		t.Errorf("by unique name: %+v %v", found, err)
	}

	if _, err := store.items.Get(store.db, K(U64(99))); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing record: %v", err)
	}
}

// Saving a changed record moves its index keys: the old ones are gone, and
// the counter follows the record from one level to the other.
func TestSaveMovesIndexKeys(t *testing.T) {
	store := newStore(t)
	store.insert(t, item{ID: 1, Project: 1, Level: 1, Trace: "old", Name: "first"})

	err := store.db.Update(false, func(batch *Batch) error {
		return store.items.Save(batch, item{ID: 1, Project: 2, Level: 2, Name: "renamed"})
	})

	if err != nil {
		t.Fatal(err)
	}

	store.check(t)

	if records, _ := store.items.By("project", U32(1)).All(store.db); len(records) != 0 {
		t.Errorf("old project still lists it: %v", records)
	}

	if records, _ := store.items.By("trace").All(store.db); len(records) != 0 {
		t.Errorf("a trace is left: %v", records)
	}

	if _, err := store.items.GetBy(store.db, "name", K(Text("first"))); !errors.Is(err, ErrNotFound) {
		t.Errorf("old name still taken: %v", err)
	}

	if store.db.Counter(K(Text("item"), U8(1))) != 0 || store.db.Counter(K(Text("item"), U8(2))) <= 0 {
		t.Errorf("counters %v", store.db.Counters())
	}
}

// A unique key held by another record is refused, also within one batch;
// the same record may save it again.
func TestUniqueIndex(t *testing.T) {
	store := newStore(t)
	store.insert(t, item{ID: 1, Name: "taken"})

	var conflict ErrConflict

	err := store.db.Update(false, func(batch *Batch) error { return store.items.Insert(batch, item{ID: 2, Name: "taken"}) })

	if !errors.As(err, &conflict) || conflict.Index != "name" {
		t.Errorf("a taken name: %v", err)
	}

	err = store.db.Update(false, func(batch *Batch) error {
		if err := store.items.Insert(batch, item{ID: 3, Name: "new"}); err != nil {
			return err
		}

		return store.items.Insert(batch, item{ID: 4, Name: "new"})
	})

	if !errors.As(err, &conflict) {
		t.Errorf("a name taken earlier in the batch: %v", err)
	}

	if _, err := store.items.Get(store.db, K(U64(3))); !errors.Is(err, ErrNotFound) {
		t.Error("a failed update wrote part of its batch")
	}

	if err := store.db.Update(false, func(batch *Batch) error { return store.items.Save(batch, item{ID: 1, Name: "taken", Level: 2}) }); err != nil {
		t.Errorf("the holder saving again: %v", err)
	}

	store.check(t)
}

// countingEngine counts its point reads.
type countingEngine struct {
	Engine
	gets int
}

func (engine *countingEngine) Get(key []byte) ([]byte, error) {
	engine.gets++

	return engine.Engine.Get(key)
}

// A rewrite reads no unique key the old record held already: only a key it takes anew is checked.
func TestRewriteReadsNoUniqueKeyItHolds(t *testing.T) {
	engine := &countingEngine{Engine: newMemoryEngine()}
	store := openStore(t, engine)

	t.Cleanup(func() { _ = store.db.Close() })

	old := item{ID: 1, Name: "taken"}
	store.insert(t, old)

	write := func(record item) int {
		t.Helper()

		engine.gets = 0

		err := store.db.Update(false, func(batch *Batch) error {
			_, err := store.items.Write(batch, record, &Entry[item]{Record: old})

			return err
		})

		if err != nil {
			t.Fatal(err)
		}

		old = record

		return engine.gets
	}

	if gets := write(item{ID: 1, Name: "taken", Level: 2}); gets != 0 {
		t.Errorf("the same name read %d times", gets)
	}

	if gets := write(item{ID: 1, Name: "renamed", Level: 2}); gets != 1 {
		t.Errorf("a new name read %d times, want 1", gets)
	}

	store.check(t)
}

// Deleting removes the index keys and takes the bytes back from the
// counter, whether the record comes from a walk or by key.
func TestDelete(t *testing.T) {
	store := newStore(t)

	for id := uint64(1); id <= 4; id++ {
		store.insert(t, item{ID: id, Project: 1, Level: 3, Trace: "t", Name: fmt.Sprintf("n%d", id)})
	}

	err := store.db.Update(false, func(batch *Batch) error {
		if _, err := store.items.DeleteKey(batch, K(U64(1))); err != nil {
			return err
		}

		if err := store.items.Delete(batch, item{ID: 2, Project: 1, Level: 3, Trace: "t", Name: "n2"}); err != nil {
			return err
		}

		return store.items.By("project", U32(1)).From(U8(3), U64(3)).Each(store.db, func(entry Entry[item]) (bool, error) {
			store.items.DeleteEntry(batch, entry)

			return true, nil
		})
	})

	if err != nil {
		t.Fatal(err)
	}

	iterator := store.db.Iterate(nil, nil)

	for valid := iterator.First(); valid; valid = iterator.Next() {
		if !bytes.HasPrefix(iterator.Key(), []byte("meta/")) && !bytes.HasPrefix(iterator.Key(), []byte("stale/")) && !bytes.HasPrefix(iterator.Key(), []byte("staled/")) {
			t.Errorf("left after deleting everything: %q", iterator.Key())
		}
	}

	_ = iterator.Close()

	if counters := store.db.Counters(); len(counters) != 0 {
		t.Errorf("counters %v", counters)
	}

	if store.items.Stale(store.db) == 0 {
		t.Error("the deletes left nothing stale")
	}
}

// Check finds an index key that is missing and one that points nowhere.
func TestCheckFindsProblems(t *testing.T) {
	store := newStore(t)
	store.insert(t, item{ID: 1, Project: 1, Trace: "t"}, item{ID: 2, Project: 1})

	batch := NewBatch(store.db.Engine)
	batch.Delete(store.items.indexes["trace"].prefix.With(Text("t"), U64(1)))
	batch.Delete(store.items.primaryKey(K(U64(2))))

	if err := store.db.Write(batch, false); err != nil {
		t.Fatal(err)
	}

	problems, err := store.items.Check(store.db)

	if err != nil || len(problems) != 2 {
		t.Fatalf("problems %v %v", problems, err)
	}
}

// Sequence numbers keep growing across a restart, also after a crash
// (numbers handed out but never stored are skipped), and counters survive:
// a second DB opened on the same engine reads only what was stored.
func TestRestart(t *testing.T) {
	engine := newMemoryEngine()
	store := openStore(t, engine)

	var err error

	store.insert(t, item{ID: 1, Level: 1})

	var last uint64

	for range 3 {
		if last, err = store.db.Next(); err != nil {
			t.Fatal(err)
		}
	}

	if size, err := store.db.Size(); err != nil || size == 0 {
		t.Errorf("size %d %v", size, err)
	}

	counted := store.db.Counter(K(Text("item"), U8(1)))
	store = openStore(t, engine)

	if next, err := store.db.Next(); err != nil || next <= last {
		t.Errorf("after a restart: %d, before %d (%v)", next, last, err)
	}

	if counter := store.db.Counter(K(Text("item"), U8(1))); counter != counted || counted == 0 {
		t.Errorf("counter %d, before %d", counter, counted)
	}
}

// Has finds a stored key and nothing else, a key that only starts like it included.
func TestHas(t *testing.T) {
	store := newStore(t)
	store.insert(t, item{ID: 1, Project: 1})

	for key, want := range map[string]bool{string(K(U64(1))): true, string(K(U64(2))): false, string(K(U64(1))[:7]): false} {
		if found, err := store.items.Has(store.db, Key(key)); err != nil || found != want {
			t.Errorf("Has(%x) = %v, %v; want %v", key, found, err, want)
		}
	}

	err := store.db.Update(false, func(batch *Batch) error {
		if err := store.items.Insert(batch, item{ID: 2, Project: 1}); err != nil {
			return err
		}

		if found, err := store.items.Has(batch, K(U64(2))); err != nil || !found {
			t.Errorf("Has in the batch that put it = %v, %v", found, err)
		}

		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
}

// compactingEngine runs during on every CompactRange, as a write that comes while a compaction runs.
type compactingEngine struct {
	*memoryEngine
	during func()
}

func (engine compactingEngine) CompactRange(lower, upper []byte) error {
	if engine.during != nil {
		engine.during()
	}

	return engine.memoryEngine.CompactRange(lower, upper)
}

// Deletes and rewrites count as stale, in the bytes their counters lose,
// across a restart; a compaction takes off what was stale when it started, and
// a delete written while it runs stays counted.
func TestStale(t *testing.T) {
	engine := &compactingEngine{memoryEngine: newMemoryEngine()}
	store := openStore(t, engine)
	store.insert(t, item{ID: 1, Level: 1, Name: "one"}, item{ID: 2, Level: 1}, item{ID: 3, Level: 1})

	counted := store.db.Counter(K(Text("item"), U8(1)))
	update := func(change func(batch *Batch) error) {
		t.Helper()

		if err := store.db.Update(false, change); err != nil {
			t.Fatal(err)
		}
	}

	update(func(batch *Batch) error {
		_, err := store.items.DeleteKey(batch, K(U64(2)))

		return err
	})

	// A delete leaves the whole record; a rewrite leaves the old value and
	// the key, while index keys that stay the same are not written again.
	size := counted - store.db.Counter(K(Text("item"), U8(1)))
	old, err := store.items.GetEntry(store.db, K(U64(1)))

	if err != nil {
		t.Fatal(err)
	}

	update(func(batch *Batch) error { return store.items.Save(batch, item{ID: 1, Level: 1, Name: "one"}) })

	if want := size + int64(len(store.items.primaryKey(K(U64(1))))+old.Size); store.items.Stale(store.db) != want {
		t.Fatalf("stale %d, want %d: item 2 and the old value of item 1", store.items.Stale(store.db), want)
	}

	before := store.items.Stale(store.db)
	store = openStore(t, engine)

	if store.items.Stale(store.db) != before {
		t.Fatalf("stale %d after a restart, %d before", store.items.Stale(store.db), before)
	}

	var during int64

	engine.during = func() {
		engine.during = nil

		update(func(batch *Batch) error {
			_, err := store.items.DeleteKey(batch, K(U64(3)))

			return err
		})

		during = store.items.Stale(store.db) - before
	}

	if err := store.compact(); err != nil {
		t.Fatal(err)
	}

	if during <= 0 || store.items.Stale(store.db) != during {
		t.Errorf("stale %d after compacting, %d deleted while it ran", store.items.Stale(store.db), during)
	}
}

// Two compactions at once (a project's purge beside the size check) take
// off what was stale once, not twice.
func TestStaleCompactedTwiceAtOnce(t *testing.T) {
	engine := &compactingEngine{memoryEngine: newMemoryEngine()}
	store := openStore(t, engine)
	store.insert(t, item{ID: 1}, item{ID: 2})

	if err := store.db.Update(false, func(batch *Batch) error {
		_, err := store.items.DeleteKey(batch, K(U64(1)))

		return err
	}); err != nil {
		t.Fatal(err)
	}

	other := make(chan error, 1)

	engine.during = func() {
		engine.during = nil

		go func() { other <- store.compact() }()

		time.Sleep(50 * time.Millisecond) // the other compaction would read the count meanwhile
	}

	if err := store.compact(); err != nil {
		t.Fatal(err)
	}

	if err := <-other; err != nil {
		t.Fatal(err)
	}

	if stale := store.items.Stale(store.db); stale != 0 {
		t.Errorf("stale %d after two compactions", stale)
	}
}

// A compaction made in parts takes off only what was stale at its mark and
// no other compaction took off meanwhile: records deleted after another
// compaction stay counted, which it may not have reached.
func TestStaleTakenOnceAcrossCompactions(t *testing.T) {
	store := openStore(t, newMemoryEngine())
	store.insert(t, item{ID: 1}, item{ID: 2}, item{ID: 3})

	remove := func(id uint64) {
		t.Helper()

		if err := store.db.Update(false, func(batch *Batch) error {
			_, err := store.items.DeleteKey(batch, K(U64(id)))

			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	remove(1)

	mark := store.items.StaleMark(store.db)

	if err := store.compact(); err != nil {
		t.Fatal(err)
	}

	remove(2)

	deleted := store.items.Stale(store.db)

	if taken, err := store.items.TakeStale(store.db, mark); err != nil || taken != 0 {
		t.Fatalf("took %d (%v) that another compaction had taken", taken, err)
	}

	if stale := store.items.Stale(store.db); stale != deleted || stale == 0 {
		t.Errorf("stale %d, want %d deleted after the other compaction", stale, deleted)
	}

	store = openStore(t, store.db.Engine)
	mark = store.items.StaleMark(store.db)

	remove(3)

	if taken, err := store.items.TakeStale(store.db, mark); err != nil || taken != deleted {
		t.Fatalf("took %d (%v) after a restart, want %d", taken, err, deleted)
	}
}

// A rewrite that keeps its index keys while a compaction runs does not make
// that compaction take off less than was stale at its mark.
func TestStaleTakenWholeAfterRewrites(t *testing.T) {
	store := newStore(t)
	store.insert(t, item{ID: 1, Trace: "trace"}, item{ID: 2})

	if err := store.db.Update(false, func(batch *Batch) error {
		_, err := store.items.DeleteKey(batch, K(U64(2)))

		return err
	}); err != nil {
		t.Fatal(err)
	}

	deleted := store.items.Stale(store.db)
	mark := store.items.StaleMark(store.db)

	if err := store.db.Update(false, func(batch *Batch) error {
		return store.items.Save(batch, item{ID: 1, Trace: "trace", Name: "renamed"})
	}); err != nil {
		t.Fatal(err)
	}

	if taken, err := store.items.TakeStale(store.db, mark); err != nil || taken != deleted {
		t.Fatalf("took %d (%v), want %d stale at the mark", taken, err, deleted)
	}
}

func TestQueryDeleteRemovesOnlyMatchingRecords(t *testing.T) {
	store := newStore(t)
	store.insert(t,
		item{ID: 1, Project: 1, Level: 1, Trace: "a", Name: "one"},
		item{ID: 2, Project: 1, Level: 2, Trace: "a", Name: "two"},
		item{ID: 3, Project: 2, Level: 1, Trace: "b", Name: "three"},
	)

	err := store.db.Update(false, func(batch *Batch) error {
		return store.items.By("project", U32(1)).Where(func(record item) bool { return record.Level == 1 }).Delete(batch)
	})

	if err != nil {
		t.Fatal(err)
	}

	left, err := store.items.Primary().All(store.db)

	if err != nil {
		t.Fatal(err)
	}

	if got := ids(left); !slices.Equal(got, []uint64{2, 3}) {
		t.Fatalf("left %v, want [2 3]", got)
	}

	if traced, err := store.items.By("trace", Text("a")).All(store.db); err != nil || !slices.Equal(ids(traced), []uint64{2}) {
		t.Fatalf("trace a: %v %v", ids(traced), err)
	}

	store.check(t)
}
