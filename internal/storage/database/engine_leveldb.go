package database

// The engine this binary is built with; the only file that names it.

import (
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/kv/leveldb"
)

// engineName is the engine's directory in DATA_DIR.
const engineName = leveldb.Name

// EngineMemoryBytes is what the engine holds in memory at most.
const EngineMemoryBytes = leveldb.MemoryBytes

func openEngine(dir string) (kv.Engine, error) { return leveldb.Open(dir) }

func openEngineReadOnly(dir string) (kv.Engine, error) { return leveldb.OpenReadOnly(dir) }

func openMemoryEngine() kv.Engine { return leveldb.OpenMemory() }
