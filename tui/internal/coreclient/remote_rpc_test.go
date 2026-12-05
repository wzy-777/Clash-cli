package coreclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoteOutOfOrderResponses(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	memoryCh := make(chan struct {
		stats MemoryStats
		err   error
	}, 1)
	initializedCh := make(chan struct {
		value bool
		err   error
	}, 1)
	go func() {
		stats, err := client.Memory()
		memoryCh <- struct {
			stats MemoryStats
			err   error
		}{stats, err}
	}()
	go func() {
		value, err := client.Initialized()
		initializedCh <- struct {
			value bool
			err   error
		}{value, err}
	}()

	first := fake.readCall(t)
	second := fake.readCall(t)
	calls := map[string]fakeCall{first.Method: first, second.Method: second}
	if len(calls) != 2 {
		t.Fatalf("calls used the same method twice: %q and %q", first.Method, second.Method)
	}
	memoryCall, ok := calls["core.memory"]
	if !ok {
		t.Fatalf("no core.memory call among %q and %q", first.Method, second.Method)
	}
	initializedCall, ok := calls["core.initialized"]
	if !ok {
		t.Fatalf("no core.initialized call among %q and %q", first.Method, second.Method)
	}

	fake.respondJSON(t, initializedCall.ID, `true`)
	fake.respondJSON(t, memoryCall.ID, `{"rss":1234}`)

	memory := waitFor(t, memoryCh)
	if memory.err != nil || memory.stats.Rss != 1234 {
		t.Fatalf("memory = %+v, %v", memory.stats, memory.err)
	}
	initialized := waitFor(t, initializedCh)
	if initialized.err != nil || !initialized.value {
		t.Fatalf("initialized = %v, %v", initialized.value, initialized.err)
	}
}

func TestRemoteRequestTimeoutAndLateResponse(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 100 * time.Millisecond})
	type memoryResult struct {
		stats MemoryStats
		err   error
	}
	firstCh := make(chan memoryResult, 1)
	go func() {
		stats, err := client.Memory()
		firstCh <- memoryResult{stats, err}
	}()
	firstCall := fake.readCall(t)
	first := waitFor(t, firstCh)
	if code := remoteErrorCode(first.err); code != codeRequestTimeout {
		t.Fatalf("timeout error code = %q, want %q (err %v)", code, codeRequestTimeout, first.err)
	}

	client.timeouts.Default = 2 * time.Second
	secondCh := make(chan memoryResult, 1)
	go func() {
		stats, err := client.Memory()
		secondCh <- memoryResult{stats, err}
	}()
	secondCall := fake.readCall(t)
	fake.respondJSON(t, firstCall.ID, `{"rss":1}`)
	fake.respondJSON(t, secondCall.ID, `{"rss":2}`)
	second := waitFor(t, secondCh)
	if second.err != nil || second.stats.Rss != 2 {
		t.Fatalf("memory after a late response = %+v, %v", second.stats, second.err)
	}
}

func TestRemoteDisconnectFailsPendingCalls(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	errCh := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := client.Memory()
			errCh <- err
		}()
	}
	fake.readCall(t)
	fake.readCall(t)
	if err := fake.conn.Close(); err != nil {
		t.Fatalf("close fake core: %v", err)
	}
	for range 2 {
		if code := remoteErrorCode(waitFor(t, errCh)); code != codeTransportDisconnected {
			t.Fatalf("pending call error code = %q, want %q", code, codeTransportDisconnected)
		}
	}
	select {
	case _, open := <-client.Events():
		if open {
			t.Fatal("events channel stayed open after disconnect")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("events channel was not closed after disconnect")
	}
}

func TestRemoteEventsInterleavedWithResponses(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	fake.sendEvents(t,
		Event{Type: "log", Data: json.RawMessage(`{"LogLevel":"info","Payload":"first"}`)},
		Event{Type: "delay", Data: json.RawMessage(`{"name":"n","url":"u","value":12}`)},
	)
	first := waitFor(t, client.Events())
	if len(first) != 2 {
		t.Fatalf("first batch has %d events, want 2", len(first))
	}
	if first[0].Type != "log" || first[1].Type != "delay" {
		t.Fatalf("first batch types = %q, %q", first[0].Type, first[1].Type)
	}
	if log, ok := first[0].Log(); !ok || log.Payload != "first" {
		t.Fatalf("log event = %+v, %v", log, ok)
	}

	statsCh := make(chan struct {
		stats MemoryStats
		err   error
	}, 1)
	go func() {
		stats, err := client.Memory()
		statsCh <- struct {
			stats MemoryStats
			err   error
		}{stats, err}
	}()
	call := fake.readCall(t)
	fake.sendEvents(t, Event{Type: "loaded", Data: json.RawMessage(`"profile"`)})
	fake.respondJSON(t, call.ID, `{"rss":5}`)

	second := waitFor(t, client.Events())
	if len(second) != 1 || second[0].Type != "loaded" {
		t.Fatalf("second batch = %+v", second)
	}
	result := waitFor(t, statsCh)
	if result.err != nil || result.stats.Rss != 5 {
		t.Fatalf("memory = %+v, %v", result.stats, result.err)
	}
}

func TestRemoteSpilledResponses(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	responseDir := filepath.Join(client.dataDir, "responses")
	if err := os.MkdirAll(responseDir, 0o700); err != nil {
		t.Fatalf("create response directory: %v", err)
	}

	t.Run("accepts and deletes a spill file", func(t *testing.T) {
		spillPath := filepath.Join(responseDir, "spill.json")
		if err := os.WriteFile(spillPath, []byte(`{"all":["g"],"proxies":{}}`), 0o600); err != nil {
			t.Fatalf("write spill file: %v", err)
		}
		proxiesCh := make(chan struct {
			data ProxiesData
			err  error
		}, 1)
		go func() {
			data, err := client.Proxies()
			proxiesCh <- struct {
				data ProxiesData
				err  error
			}{data, err}
		}()
		call := fake.readCall(t)
		fake.respondFile(t, call.ID, spillPath)
		result := waitFor(t, proxiesCh)
		if result.err != nil {
			t.Fatalf("proxies: %v", result.err)
		}
		if len(result.data.All) != 1 || result.data.All[0] != "g" {
			t.Fatalf("proxies = %+v", result.data)
		}
		if _, err := os.Lstat(spillPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("spill file still exists after read: %v", err)
		}
	})

	t.Run("rejects a file outside the response directory", func(t *testing.T) {
		outsidePath := filepath.Join(client.dataDir, "outside.json")
		if err := os.WriteFile(outsidePath, []byte(`{"all":[]}`), 0o600); err != nil {
			t.Fatalf("write outside file: %v", err)
		}
		errCh := make(chan error, 1)
		go func() {
			_, err := client.Proxies()
			errCh <- err
		}()
		call := fake.readCall(t)
		fake.respondFile(t, call.ID, outsidePath)
		err := waitFor(t, errCh)
		if code := remoteErrorCode(err); code != codeSpillError {
			t.Fatalf("outside spill error code = %q, want %q (err %v)", code, codeSpillError, err)
		}
		if _, err := os.Lstat(outsidePath); err != nil {
			t.Fatalf("outside file was removed: %v", err)
		}
	})

	t.Run("rejects a symlink inside the response directory", func(t *testing.T) {
		targetPath := filepath.Join(client.dataDir, "target.json")
		if err := os.WriteFile(targetPath, []byte(`{"all":["secret"]}`), 0o600); err != nil {
			t.Fatalf("write target file: %v", err)
		}
		linkPath := filepath.Join(responseDir, "link.json")
		if err := os.Symlink(targetPath, linkPath); err != nil {
			t.Fatalf("create symlink: %v", err)
		}
		errCh := make(chan error, 1)
		go func() {
			_, err := client.Proxies()
			errCh <- err
		}()
		call := fake.readCall(t)
		fake.respondFile(t, call.ID, linkPath)
		err := waitFor(t, errCh)
		if code := remoteErrorCode(err); code != codeSpillError {
			t.Fatalf("symlink spill error code = %q, want %q (err %v)", code, codeSpillError, err)
		}
		if _, err := os.Lstat(targetPath); err != nil {
			t.Fatalf("symlink target was removed: %v", err)
		}
		if _, err := os.Lstat(linkPath); err != nil {
			t.Fatalf("symlink was removed: %v", err)
		}
	})
}

func TestRemoteCoreError(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	errCh := make(chan error, 1)
	go func() {
		errCh <- client.SetupConfig(Options{}, nil)
	}()
	call := fake.readCall(t)
	if call.Method != "config.setup" {
		t.Fatalf("method = %q, want config.setup", call.Method)
	}
	fake.respondError(t, call.ID, "config_rejected", "invalid profile")
	err := waitFor(t, errCh)
	if !IsConfigRejected(err) {
		t.Fatalf("error = %v, want a config_rejected error", err)
	}
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Message != "invalid profile" {
		t.Fatalf("error = %#v, want message %q", err, "invalid profile")
	}
}

func TestRemoteMethods(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	testCases := []struct {
		name      string
		method    string
		args      string
		result    string
		expectErr string
		call      func() error
	}{
		{
			name:   "init",
			method: "core.init",
			args:   fmt.Sprintf(`{"home-dir":%q,"version":3}`, client.dataDir),
			result: "null",
			call:   func() error { return client.Init(3) },
		},
		{
			name:   "initialized",
			method: "core.initialized",
			args:   "null",
			result: "true",
			call: func() error {
				initialized, err := client.Initialized()
				if err == nil && !initialized {
					return errors.New("initialized = false")
				}
				return err
			},
		},
		{
			name:   "setup config",
			method: "config.setup",
			args: `{"selected-map":{"group":"node"},"options":{"test-url":"http://test",` +
				`"skip-cert-verify":true,"delay-test-timeout":1500,"mitm-capture":true}}`,
			result: "null",
			call: func() error {
				return client.SetupConfig(Options{
					TestURL:          "http://test",
					SkipCertVerify:   true,
					DelayTestTimeout: 1500,
					MITMCapture:      true,
				}, map[string]string{"group": "node"})
			},
		},
		{
			name:   "update config",
			method: "config.update",
			args: `{"allow-lan":true,"mixed-port":8080,"port":8081,"socks-port":1080,` +
				`"mode":"global","log-level":"debug","ipv6":true,"tcp-concurrent":true,` +
				`"unified-delay":false,"authentication":["u:p"],` +
				`"options":{"test-url":"http://test","skip-cert-verify":true,` +
				`"delay-test-timeout":1500,"mitm-capture":false}}`,
			result: "null",
			call: func() error {
				allowLan, ipv6, tcpConcurrent, unifiedDelay := true, true, true, false
				mixedPort, port, socksPort := 8080, 8081, 1080
				mode, logLevel := "global", "debug"
				users := []string{"u:p"}
				return client.UpdateConfig(UpdateParams{
					AllowLan:       &allowLan,
					MixedPort:      &mixedPort,
					Port:           &port,
					SocksPort:      &socksPort,
					Mode:           &mode,
					LogLevel:       &logLevel,
					IPv6:           &ipv6,
					TCPConcurrent:  &tcpConcurrent,
					UnifiedDelay:   &unifiedDelay,
					Authentication: &users,
					Options: &Options{
						TestURL:          "http://test",
						SkipCertVerify:   true,
						DelayTestTimeout: 1500,
					},
				})
			},
		},
		{
			name:   "start listener",
			method: "listener.start",
			args:   "null",
			result: "null",
			call:   client.StartListener,
		},
		{
			name:   "stop listener",
			method: "listener.stop",
			args:   "null",
			result: "null",
			call:   client.StopListener,
		},
		{
			name:   "start log",
			method: "log.start",
			args:   "null",
			result: "null",
			call:   client.StartLog,
		},
		{
			name:   "stop log",
			method: "log.stop",
			args:   "null",
			result: "null",
			call:   client.StopLog,
		},
		{
			name:   "proxies",
			method: "proxy.list",
			args:   "null",
			result: `{"all":["g"],"proxies":{"g":{"name":"g"}}}`,
			call: func() error {
				data, err := client.Proxies()
				if err != nil {
					return err
				}
				if len(data.All) != 1 || data.All[0] != "g" {
					return fmt.Errorf("proxies = %+v", data)
				}
				if _, ok := data.Proxies["g"]; !ok {
					return errors.New("proxy g is missing")
				}
				return nil
			},
		},
		{
			name:   "select",
			method: "proxy.select",
			args:   `{"group-name":"g","proxy-name":"p"}`,
			result: `{"message":"switched","changed":true}`,
			call: func() error {
				result, err := client.Select("g", "p")
				if err != nil {
					return err
				}
				if !result.Changed || result.Message != "switched" {
					return fmt.Errorf("select = %+v", result)
				}
				return nil
			},
		},
		{
			name:   "test delay",
			method: "proxy.testDelay",
			args:   `{"proxy-name":"n","test-url":"http://test","timeout":2500}`,
			result: `{"url":"http://test","name":"n","value":42}`,
			call: func() error {
				delay, err := client.TestDelay("n", "http://test", 2500)
				if err != nil {
					return err
				}
				if delay == nil || delay.Name != "n" || delay.Value != 42 {
					return fmt.Errorf("delay = %+v", delay)
				}
				return nil
			},
		},
		{
			name:   "traffic",
			method: "traffic.current",
			args:   `{"only-proxy":true}`,
			result: `{"up":11,"down":22}`,
			call: func() error {
				traffic, err := client.Traffic(true)
				if err != nil {
					return err
				}
				if traffic.Up != 11 || traffic.Down != 22 {
					return fmt.Errorf("traffic = %+v", traffic)
				}
				return nil
			},
		},
		{
			name:   "total traffic",
			method: "traffic.total",
			args:   `{"only-proxy":true}`,
			result: `{"up":33,"down":44}`,
			call: func() error {
				traffic, err := client.TotalTraffic(true)
				if err != nil {
					return err
				}
				if traffic.Up != 33 || traffic.Down != 44 {
					return fmt.Errorf("total traffic = %+v", traffic)
				}
				return nil
			},
		},
		{
			name:   "connections",
			method: "connection.list",
			args:   "null",
			result: `{"downloadTotal":10,"uploadTotal":20,"connections":[],"memory":30}`,
			call: func() error {
				snapshot, err := client.Connections()
				if err != nil {
					return err
				}
				if snapshot.DownloadTotal != 10 || snapshot.UploadTotal != 20 || snapshot.Memory != 30 {
					return fmt.Errorf("snapshot = %+v", snapshot)
				}
				return nil
			},
		},
		{
			name:   "close connection",
			method: "connection.close",
			args:   `{"id":"c1"}`,
			result: "null",
			call:   func() error { return client.CloseConnection("c1") },
		},
		{
			name:   "close all connections",
			method: "connection.closeAll",
			args:   "null",
			result: "null",
			call:   client.CloseAllConnections,
		},
		{
			name:   "memory",
			method: "core.memory",
			args:   "null",
			result: `{"rss":4096}`,
			call: func() error {
				stats, err := client.Memory()
				if err != nil {
					return err
				}
				if stats.Rss != 4096 {
					return fmt.Errorf("memory = %+v", stats)
				}
				return nil
			},
		},
		{
			name:   "validate config",
			method: "config.validate",
			args:   `{"path":"/tmp/profile.yaml"}`,
			result: "null",
			call:   func() error { return client.ValidateConfig("/tmp/profile.yaml") },
		},
		{
			name:      "validate config message",
			method:    "config.validate",
			args:      `{"path":"/tmp/broken.yaml"}`,
			result:    `"invalid profile"`,
			expectErr: "invalid profile",
			call:      func() error { return client.ValidateConfig("/tmp/broken.yaml") },
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultCh := make(chan error, 1)
			go func() {
				resultCh <- testCase.call()
			}()
			call := fake.readCall(t)
			if call.Method != testCase.method {
				t.Fatalf("method = %q, want %q", call.Method, testCase.method)
			}
			assertJSONEqual(t, call.Arguments, testCase.args)
			fake.respondJSON(t, call.ID, testCase.result)
			err := waitFor(t, resultCh)
			if testCase.expectErr != "" {
				if err == nil || err.Error() != testCase.expectErr {
					t.Fatalf("error = %v, want %q", err, testCase.expectErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("call failed: %v", err)
			}
		})
	}
}

func TestRemoteConcurrentCalls(t *testing.T) {
	const callCount = 12
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 5 * time.Second})
	type memoryResult struct {
		stats MemoryStats
		err   error
	}
	results := make(chan memoryResult, callCount)
	for range callCount {
		go func() {
			stats, err := client.Memory()
			results <- memoryResult{stats, err}
		}()
	}

	calls := make([]fakeCall, 0, callCount)
	ids := make(map[string]bool, callCount)
	for range callCount {
		call := fake.readCall(t)
		if ids[call.ID] {
			t.Fatalf("duplicate request id %q", call.ID)
		}
		ids[call.ID] = true
		calls = append(calls, call)
	}
	for index := len(calls) - 1; index >= 0; index-- {
		fake.respondJSON(t, calls[index].ID, fmt.Sprintf(`{"rss":%d}`, index+1))
	}

	seen := make(map[uint64]bool, callCount)
	for range callCount {
		result := waitFor(t, results)
		if result.err != nil {
			t.Fatalf("concurrent call failed: %v", result.err)
		}
		if result.stats.Rss == 0 || seen[result.stats.Rss] {
			t.Fatalf("unexpected or duplicate rss %d", result.stats.Rss)
		}
		seen[result.stats.Rss] = true
	}
}

func TestRemoteRejectsOversizedSpill(t *testing.T) {
	client, fake := startRemotePair(t, RemoteTimeouts{Default: 2 * time.Second})
	responseDir := filepath.Join(client.dataDir, "responses")
	if err := os.MkdirAll(responseDir, 0o700); err != nil {
		t.Fatalf("create response directory: %v", err)
	}
	spillPath := filepath.Join(responseDir, "large.json")
	file, err := os.Create(spillPath)
	if err != nil {
		t.Fatalf("create spill file: %v", err)
	}
	if err := file.Truncate(remoteSpillMax + 1); err != nil {
		_ = file.Close()
		t.Fatalf("truncate spill file: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close spill file: %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		_, err := client.Proxies()
		errCh <- err
	}()
	call := fake.readCall(t)
	fake.respondFile(t, call.ID, spillPath)
	err = waitFor(t, errCh)
	if code := remoteErrorCode(err); code != codeSpillError {
		t.Fatalf("oversized spill error code = %q, want %q (err %v)", code, codeSpillError, err)
	}
}
