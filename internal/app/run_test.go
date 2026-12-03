package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/storetest"
)

// serve runs serveLimited on a local port and returns its address.
func serve(t *testing.T, most int) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	httpServer, limited := serveLimited(handler, listener, most)

	go func() { _ = httpServer.Serve(limited) }()

	t.Cleanup(func() { _ = httpServer.Close() })

	return "http://" + listener.Addr().String()
}

func get(t *testing.T, client *http.Client, address string, header http.Header) int {
	t.Helper()

	request, err := http.NewRequest(http.MethodGet, address+"/health", nil)

	if err != nil {
		t.Fatal(err)
	}

	request.Header = header
	response, err := client.Do(request)

	if err != nil {
		t.Fatal(err)
	}

	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()

	return response.StatusCode
}

func TestHeadersOverTheLimit(t *testing.T) {
	address := serve(t, config.MaxConnections)
	client := &http.Client{Timeout: 5 * time.Second}

	if status := get(t, client, address, http.Header{"X-Large": {strings.Repeat("a", 60<<10)}}); status != http.StatusOK {
		t.Fatalf("60 KiB of headers: %d", status)
	}

	if status := get(t, client, address, http.Header{"X-Large": {strings.Repeat("a", 80<<10)}}); status != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("80 KiB of headers: %d, want 431", status)
	}
}

// With every connection taken by idle keep-alive ones, a new client (the
// healthcheck) is served at once: the idle ones are closed to make room.
func TestIdleConnectionsMakeRoom(t *testing.T) {
	address := serve(t, 2)

	for range 2 {
		idle := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}

		if status := get(t, idle, address, nil); status != http.StatusOK {
			t.Fatal(status)
		}
	}

	healthcheck := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second}

	if status := get(t, healthcheck, address, nil); status != http.StatusOK {
		t.Fatal(status)
	}
}

// Connections still busy when the listener fills are closed once they turn
// idle: the listener keeps making room while it waits.
func TestConnectionsTurningIdleMakeRoom(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Hold") != "" {
			<-release
		}

		_, _ = io.WriteString(w, "ok")
	})
	httpServer, limited := serveLimited(handler, listener, 2)

	go func() { _ = httpServer.Serve(limited) }()

	t.Cleanup(func() { _ = httpServer.Close() })

	address := "http://" + listener.Addr().String()
	held := make(chan int, 2)

	for range 2 {
		go func() {
			client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}

			held <- get(t, client, address, http.Header{"X-Hold": {"1"}})
		}()
	}

	// Both requests are being served and the listener waits for a slot; then they turn idle.
	time.Sleep(300 * time.Millisecond)
	close(release)

	for range 2 {
		if status := <-held; status != http.StatusOK {
			t.Fatal(status)
		}
	}

	healthcheck := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second}

	if status := get(t, healthcheck, address, nil); status != http.StatusOK {
		t.Fatal(status)
	}
}

// An upload stalled at the stop outlasts requestsTimeout (BodyReadTimeout is
// longer): its connection is closed and the stop ends without an error (exit 0).
func TestStalledUploadDoesNotFailTheStop(t *testing.T) {
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())
	settings := &config.Config{AppName: config.DefaultAppName, DataDir: t.TempDir()}
	built, err := New(context.Background(), Options{Settings: settings, Logger: slog.New(slog.DiscardHandler), Store: db, Version: "test"})

	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	returned := make(chan error, 1)

	go func() { returned <- built.Run(ctx, listener) }()

	connection, err := net.Dial("tcp", listener.Addr().String())

	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = connection.Close() }()

	_, _ = fmt.Fprintf(connection, "POST %s HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1000\r\n\r\n{\"event_id\"", fixtures.BackendEnvelopeURL)

	time.Sleep(300 * time.Millisecond)
	cancel()

	select {
	case err := <-returned:
		if err != nil {
			t.Errorf("a stop with a stalled upload returned %v", err)
		}
	case <-time.After(requestsTimeout + config.DrainTime):
		t.Fatal("Run did not return")
	}
}

// The stop's phases end before compose.yml's stop_grace_period, with room for the store's Close.
func TestStopFitsTheGracePeriod(t *testing.T) {
	compose, err := os.ReadFile("../../compose.yml")

	if err != nil {
		t.Fatal(err)
	}

	found := regexp.MustCompile(`stop_grace_period: (\S+)`).FindSubmatch(compose)

	if found == nil {
		t.Fatal("compose.yml has no stop_grace_period")
	}

	grace, err := time.ParseDuration(string(found[1]))

	if err != nil {
		t.Fatal(err)
	}

	const margin = 3 * time.Second // the lanes' last passes and the store's Close

	if phases := requestsTimeout + config.DrainTime + notifyTimeout; phases+margin > grace {
		t.Errorf("the stop takes up to %v, compose.yml gives %v", phases+margin, grace)
	}
}
