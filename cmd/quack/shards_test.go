package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Most tests change the environment or package variables, so they cannot share
// a process with t.Parallel. With QUACK_TEST_JOBS=n, the test binary instead
// runs n copies of itself at a time, each with its own part of the tests.
// With "auto", n is twice the number of CPUs, as tests often wait for the disk.
// More than that slows tests enough to miss their deadlines.
const testJobs = "QUACK_TEST_JOBS"

// Tests per process. Small enough to balance the load, as neighbors in a file
// tend to be slow together.
const shardSize = 32

// These take the longest, mostly waiting. Each gets its own process, first.
var slowTests = []string{"TestSSHLiveRefresh", "TestScatteredEditSnapshots", "TestSyncInteractiveRebase"}

// These fail when the machine is too busy, so they run before all others.
var timedTests = []string{"TestFollowManyCarets"}

func runShards(value string) int {
	fail := func(v ...any) int {
		fmt.Fprintln(os.Stderr, append([]any{testJobs + ":"}, v...)...)
		return 1
	}
	jobs, err := min(2*runtime.NumCPU(), 16), error(nil)
	if value != "auto" {
		jobs, err = strconv.Atoi(value)
	}
	if err != nil || jobs < 1 {
		return fail("want auto or a positive number, got", strconv.Quote(value))
	}
	os.Unsetenv(testJobs)
	flag.Parse()
	// Each process would overwrite the profile of the one before.
	for _, name := range []string{"run", "skip", "list", "bench", "fuzz", "coverprofile", "cpuprofile", "memprofile", "blockprofile", "mutexprofile", "trace"} {
		if f := flag.Lookup("test." + name); f != nil && f.Value.String() != "" {
			return fail("cannot be combined with -" + name)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	list, err := exec.Command(exe, "-test.list=.").Output()
	if err != nil {
		return fail("list tests:", err)
	}
	var names []string
	for _, name := range strings.Fields(string(list)) {
		if !strings.HasPrefix(name, "Benchmark") && !slices.Contains(slowTests, name) && !slices.Contains(timedTests, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return fail("found no tests")
	}
	var shards [][]string
	for _, name := range slowTests {
		shards = append(shards, []string{name})
	}
	for len(names) > shardSize {
		shards, names = append(shards, names[:shardSize]), names[shardSize:]
	}
	shards = append(shards, names)

	verbose := flag.Lookup("test.v").Value.String() != "false"
	var mu sync.Mutex // guards the output and failed
	failed := false
	run := func(shard []string) {
		args := append(slices.Clone(os.Args[1:]), "-test.run=^("+strings.Join(shard, "|")+")$")
		start := time.Now()
		out, err := exec.Command(exe, args...).CombinedOutput()
		mu.Lock()
		defer mu.Unlock()
		if err != nil || verbose {
			os.Stdout.Write(out)
		}
		if err != nil {
			failed = true
			fmt.Printf("%s to %s: %v after %.1fs\n", shard[0], shard[len(shard)-1], err, time.Since(start).Seconds())
		}
	}
	run(timedTests)
	queue := make(chan []string)
	var wg sync.WaitGroup
	for i := 0; i < jobs; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for shard := range queue {
				run(shard)
			}
		}()
	}
	for _, shard := range shards {
		queue <- shard
	}
	close(queue)
	wg.Wait()
	if failed {
		return 1
	}
	return 0
}
