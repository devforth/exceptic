package config

import (
	"testing"
	"testing/fstest"
)

func TestMemoryLimitFrom(t *testing.T) {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	scope := "/user.slice/app.slice/run-1.scope"

	cases := []struct {
		name   string
		files  fstest.MapFS
		limit  int64
		source string
	}{
		{"docker, cgroup v2", fstest.MapFS{
			"proc/self/cgroup":         file("0::/\n"),
			"sys/fs/cgroup/memory.max": file("524288000\n"),
		}, 524288000 * 75 / 100, "container"},
		{"systemd scope under a smaller parent", fstest.MapFS{
			"proc/self/cgroup": file("0::" + scope + "\n"),
			"sys/fs/cgroup/user.slice/app.slice/run-1.scope/memory.max": file("1073741824\n"),
			"sys/fs/cgroup/user.slice/memory.max":                       file("524288000\n"),
			"sys/fs/cgroup/memory.max":                                  file("max\n"),
		}, 524288000 * 75 / 100, "container"},
		{"cgroup v1", fstest.MapFS{
			"proc/self/cgroup":                           file("5:cpuacct,cpu:/\n4:memory:/\n"),
			"sys/fs/cgroup/memory/memory.limit_in_bytes": file("268435456\n"),
		}, 268435456 * 75 / 100, "container"},
		{"no limit (v2 max)", fstest.MapFS{
			"proc/self/cgroup":         file("0::/\n"),
			"sys/fs/cgroup/memory.max": file("max\n"),
		}, DefaultMemoryLimit, "default"},
		{"no limit (v1 huge value)", fstest.MapFS{
			"proc/self/cgroup":                           file("4:memory:/\n"),
			"sys/fs/cgroup/memory/memory.limit_in_bytes": file("9223372036854771712\n"),
		}, DefaultMemoryLimit, "default"},
		{"no cgroup files", fstest.MapFS{}, DefaultMemoryLimit, "default"},
	}

	for _, test := range cases {
		limit, source := MemoryLimitFrom(test.files)

		if limit != test.limit || source != test.source {
			t.Errorf("%s: got %d from %s, want %d from %s", test.name, limit, source, test.limit, test.source)
		}
	}
}
