// Package leveldb adapts goleveldb to kv.Engine; no other code imports goleveldb.
package leveldb

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/filter"
	"github.com/syndtr/goleveldb/leveldb/iterator"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/storage"
	"github.com/syndtr/goleveldb/leveldb/util"

	"github.com/devforth/exceptic/internal/storage/kv"
)

// Name names the store; its data lives in DATA_DIR/<Name>.
const Name = "leveldb"

const (
	blockCache  = 32 << 20
	writeBuffer = 16 << 20
)

// MemoryBytes is what the store holds in memory at most: its block cache and two write buffers (one being flushed).
const MemoryBytes = blockCache + 2*writeBuffer

func options() *opt.Options {
	return &opt.Options{
		BlockCacheCapacity:  blockCache,
		WriteBuffer:         writeBuffer,
		CompactionTableSize: 8 << 20,
		// Most unique-key lookups miss.
		Filter:      filter.NewBloomFilter(10),
		Compression: opt.SnappyCompression,
		// Higher level-0 limits than the defaults (4/8/12): a 10-minute flood of 20k errors a minute on 1 CPU
		// had 30 s of write delays and no pause; 85 s and pauses in 7 of 72 samples with the defaults.
		CompactionL0Trigger:    8,
		WriteL0SlowdownTrigger: 16,
		WriteL0PauseTrigger:    32,
		DisableSeeksCompaction: true,
		// The buffer pool hands blocks buffers of any larger size, which the
		// block cache counts in full: index and filter blocks of the tables are
		// pushed out, and every point read decodes its table's index again
		// (measured: an orphan walk 1m18s with it, 3 s without).
		DisableBufferPool: true,
	}
}

// Open opens (or creates) the database in dir, which only its owner may read:
// goleveldb creates its files readable by anyone.
func Open(dir string) (kv.Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	// Also a directory made before; one of another owner keeps its mode.
	_ = os.Chmod(dir, 0o700)

	return openFile(dir, options())
}

// OpenReadOnly opens the database in dir without writing to it; a writer holding it gives kv.ErrLocked.
func OpenReadOnly(dir string) (kv.Engine, error) {
	settings := options()
	settings.ReadOnly = true

	return openFile(dir, settings)
}

func openFile(dir string, settings *opt.Options) (kv.Engine, error) {
	db, err := leveldb.OpenFile(dir, settings)

	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, fmt.Errorf("%w: %w", kv.ErrLocked, err)
	}

	if err != nil {
		return nil, err
	}

	return &levelEngine{levelReader: levelReader{db: db}, db: db, dir: dir}, nil
}

// OpenMemory opens a database kept in memory, for tests.
func OpenMemory() kv.Engine {
	db, err := leveldb.Open(storage.NewMemStorage(), options())

	if err != nil {
		panic(err) // a memory storage cannot fail to open
	}

	return &levelEngine{levelReader: levelReader{db: db}, db: db}
}

// levelGetter is what a goleveldb DB and its snapshot share.
type levelGetter interface {
	Get(key []byte, ro *opt.ReadOptions) ([]byte, error)
	NewIterator(slice *util.Range, ro *opt.ReadOptions) iterator.Iterator
}

type levelReader struct {
	db      levelGetter
	options *opt.ReadOptions
}

func (reader levelReader) Get(key []byte) ([]byte, error) {
	value, err := reader.db.Get(key, reader.options)

	if errors.Is(err, leveldb.ErrNotFound) {
		return nil, kv.ErrNotFound
	}

	return value, err
}

func (reader levelReader) Iterate(lower, upper []byte) kv.Iterator {
	return levelIterator{reader.db.NewIterator(&util.Range{Start: lower, Limit: upper}, reader.options)}
}

type levelIterator struct{ iterator.Iterator }

func (it levelIterator) Close() error {
	it.Release()

	return it.Error()
}

type levelEngine struct {
	levelReader
	db  *leveldb.DB
	dir string // empty in memory
}

func (engine *levelEngine) NewWriteBatch() kv.WriteBatch { return new(leveldb.Batch) }

func (engine *levelEngine) Write(batch *kv.Batch, sync bool) error {
	if batch.Len() == 0 {
		return nil
	}

	return engine.db.Write(batch.Native().(*leveldb.Batch), &opt.WriteOptions{Sync: sync})
}

func (engine *levelEngine) Snapshot() (kv.Snapshot, error) {
	snapshot, err := engine.db.GetSnapshot()

	if err != nil {
		return nil, err
	}

	// Snapshots serve backups, whose reads should not evict the blocks ingest uses.
	reader := levelReader{db: snapshot, options: &opt.ReadOptions{DontFillCache: true}}

	return levelSnapshot{levelReader: reader, snapshot: snapshot}, nil
}

type levelSnapshot struct {
	levelReader
	snapshot *leveldb.Snapshot
}

func (snapshot levelSnapshot) Release() { snapshot.snapshot.Release() }

func (engine *levelEngine) CompactRange(lower, upper []byte) error {
	return engine.db.CompactRange(util.Range{Start: lower, Limit: upper})
}

// SizeOf reads the tables' offsets; in memory it adds up the keys and values, as Size does.
func (engine *levelEngine) SizeOf(lower, upper []byte) (int64, error) {
	if engine.dir == "" {
		return liveBytes(engine.Iterate(lower, upper))
	}

	sizes, err := engine.db.SizeOf([]util.Range{{Start: lower, Limit: upper}})

	if err != nil {
		return 0, err
	}

	return sizes.Sum(), nil
}

func liveBytes(iterator kv.Iterator) (int64, error) {
	var total int64

	for valid := iterator.First(); valid; valid = iterator.Next() {
		total += int64(len(iterator.Key()) + len(iterator.Value()))
	}

	return total, iterator.Close()
}

// infoLogs are goleveldb's text logs of its own work (compactions); they are
// not data, and their size rises and falls as they rotate.
var infoLogs = []string{"LOG", "LOG.old"}

// Size sums the files in use: the current version's tables (not those a compaction replaced
// and goleveldb has not deleted yet) and the journal and manifest; in memory, the keys and values.
func (engine *levelEngine) Size() (int64, error) {
	if engine.dir == "" {
		return liveBytes(engine.Iterate(nil, nil))
	}

	var stats leveldb.DBStats

	if err := engine.db.Stats(&stats); err != nil {
		return 0, err
	}

	total := stats.LevelSizes.Sum()

	err := filepath.WalkDir(engine.dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			// A compaction may delete a file while walking.
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}

		if entry.IsDir() || slices.Contains(infoLogs, entry.Name()) || isTable(entry.Name()) {
			return nil
		}

		info, err := entry.Info()

		if err == nil {
			total += info.Size()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}

		return nil
	})

	return total, err
}

// isTable tells a table ("000123.ldb", or the older ".sst") by its extension.
func isTable(name string) bool {
	extension := filepath.Ext(name)

	return extension == ".ldb" || extension == ".sst"
}

func (engine *levelEngine) Close() error { return engine.db.Close() }
