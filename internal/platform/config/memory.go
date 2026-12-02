package config

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
)

// ContainerMemoryPercent of the container's memory limit is the soft limit when
// GOMEMLIMIT is unset; the rest is for what the Go heap does not count.
const ContainerMemoryPercent = 75

// LimitMemory sets the Go runtime's soft limit unless GOMEMLIMIT is set, and
// returns it with where it came from: "GOMEMLIMIT", "container" or "default".
func LimitMemory() (limit int64, source string) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return debug.SetMemoryLimit(-1), "GOMEMLIMIT"
	}

	limit, source = MemoryLimitFrom(os.DirFS("/"))
	debug.SetMemoryLimit(limit)

	return limit, source
}

// MemoryLimitFrom is ContainerMemoryPercent of the smallest memory limit of the
// process's cgroup and its parents (v2, or v1's memory controller), else DefaultMemoryLimit.
func MemoryLimitFrom(root fs.FS) (limit int64, source string) {
	if container := cgroupLimit(root); container > 0 {
		return container * ContainerMemoryPercent / 100, "container"
	}

	return DefaultMemoryLimit, "default"
}

func cgroupLimit(root fs.FS) int64 {
	membership, err := fs.ReadFile(root, "proc/self/cgroup")

	if err != nil {
		return 0
	}

	var smallest int64

	scanner := bufio.NewScanner(bytes.NewReader(membership))

	for scanner.Scan() {
		// "0::/path" (v2) or "4:memory:/path" (v1).
		fields := strings.SplitN(scanner.Text(), ":", 3)

		if len(fields) != 3 {
			continue
		}

		var directory, file string

		switch {
		case fields[0] == "0" && fields[1] == "":
			directory, file = "sys/fs/cgroup", "memory.max"
		case strings.Contains(","+fields[1]+",", ",memory,"):
			directory, file = "sys/fs/cgroup/memory", "memory.limit_in_bytes"
		default:
			continue
		}

		// Inside a container's cgroup namespace the path is "/"; walking up stops at the mount.
		for group := path.Clean(fields[2]); ; group = path.Dir(group) {
			if value := readLimit(root, path.Join(directory, group, file)); value > 0 && (smallest == 0 || value < smallest) {
				smallest = value
			}

			if group == "/" || group == "." {
				break
			}
		}
	}

	return smallest
}

// readLimit is a cgroup file's limit in bytes; 0 for none ("max", v1's huge value or no file).
func readLimit(root fs.FS, name string) int64 {
	content, err := fs.ReadFile(root, strings.TrimPrefix(name, "/"))

	if err != nil {
		return 0
	}

	value, err := strconv.ParseInt(strings.TrimSpace(string(content)), 10, 64)

	if err != nil || value <= 0 || value >= 1<<50 {
		return 0
	}

	return value
}
