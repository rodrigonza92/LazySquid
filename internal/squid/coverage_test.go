package squid

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// memExecutor is an in-memory Executor fake for ACL/manager/system tests.
type memExecutor struct {
	files     map[string][]byte
	readErrs  map[string]error
	writeErrs map[string]error
	runFn     func(name string, args ...string) (string, error)
	commands  [][]string
}

func newMemExecutor() *memExecutor {
	return &memExecutor{files: map[string][]byte{}}
}

func (m *memExecutor) RunCommand(name string, args ...string) (string, error) {
	m.commands = append(m.commands, append([]string{name}, args...))
	if m.runFn != nil {
		return m.runFn(name, args...)
	}
	return "", nil
}

func (m *memExecutor) ReadFile(path string) ([]byte, error) {
	if err := m.readErrs[path]; err != nil {
		return nil, err
	}
	data, ok := m.files[path]
	if !ok {
		return nil, ErrFileNotFound
	}
	return append([]byte(nil), data...), nil
}

func (m *memExecutor) WriteFile(path string, data []byte) error {
	if err := m.writeErrs[path]; err != nil {
		return err
	}
	m.files[path] = append([]byte(nil), data...)
	return nil
}

func (m *memExecutor) TailFile(ctx context.Context, path string) (<-chan []byte, error) {
	ch := make(chan []byte)
	close(ch)
	return ch, nil
}

func (m *memExecutor) DroppedLines() int64 { return 0 }
func (m *memExecutor) Close() error        { return nil }

// --- client.go ---

func TestParseMgrInfo(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  Metrics
	}{
		{
			name: "full valid response with tabs and extra spaces",
			input: "Hits as % of all requests:\t5min: 12.5%, 60min: 30.0%\n" +
				"Average HTTP requests per minute since start: 120.0\n" +
				"CPU Usage, 5 minute avg: 3.03%\n" +
				"Maximum Resident Size: 2048 KB\n",
			want: Metrics{HitRatio: 12.5, ReqPerSec: 2, CPUPercent: 3.03, RAMMB: 2},
		},
		{
			name:  "hit ratio without 60min value",
			input: "Hits as % of all requests: 5min: 7.5%\n",
			want:  Metrics{HitRatio: 7.5},
		},
		{
			name: "malformed numbers and unknown units",
			input: "short line\n" +
				"Hits as % of all requests: 5min: abc%, 60min: 1.0%\n" +
				"Average HTTP requests per minute since start: nope\n" +
				"CPU Usage, 5 minute avg: bad%\n" +
				"Maximum Resident Size: 1024 MB\n",
			want: Metrics{},
		},
		{
			name:  "empty output",
			input: "",
			want:  Metrics{},
		},
		{
			name:  "maximum resident size missing KB token",
			input: "Maximum Resident Size: 2048\n",
			want:  Metrics{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseMgrInfo(tc.input)
			if *got != tc.want {
				t.Errorf("parseMgrInfo() = %+v, want %+v", *got, tc.want)
			}
		})
	}
}

func TestFetchMgrInfoWithExecutor(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		mem := newMemExecutor()
		mem.runFn = func(name string, args ...string) (string, error) {
			return "CPU Usage, 5 minute avg: 1.5%\n", nil
		}
		got, err := FetchMgrInfoWithExecutor(mem)
		if err != nil {
			t.Fatalf("FetchMgrInfoWithExecutor: %v", err)
		}
		if got.CPUPercent != 1.5 {
			t.Errorf("CPUPercent = %v, want 1.5", got.CPUPercent)
		}
		if len(mem.commands) != 1 || mem.commands[0][0] != "squidclient" || mem.commands[0][1] != "mgr:info" {
			t.Errorf("commands = %v, want [[squidclient mgr:info]]", mem.commands)
		}
	})

	t.Run("command error", func(t *testing.T) {
		mem := newMemExecutor()
		sentinel := errors.New("squidclient missing")
		mem.runFn = func(string, ...string) (string, error) { return "", sentinel }
		if _, err := FetchMgrInfoWithExecutor(mem); !errors.Is(err, sentinel) {
			t.Errorf("err = %v, want %v", err, sentinel)
		}
	})
}

// --- system.go ---

func TestFetchSystemStatsWithExecutor(t *testing.T) {
	tests := []struct {
		name       string
		output     string
		runErr     error
		wantStatus string
		wantPID    int32
	}{
		{
			name:       "active running with PID and no active process info",
			output:     "Active: active (running)\nMain PID: 2147483647 (squid)\n",
			wantStatus: "Running",
			wantPID:    2147483647,
		},
		{
			name:       "inactive is stopped",
			output:     "Active: inactive (dead)\n",
			wantStatus: "Stopped",
		},
		{
			name:       "dead is stopped",
			output:     "Active: dead\n",
			wantStatus: "Stopped",
		},
		{
			name:       "other active state is error",
			output:     "Active: failed (Result: exit-code)\n",
			wantStatus: "Error",
		},
		{
			name:       "command error is stopped",
			runErr:     errors.New("systemctl failed"),
			wantStatus: "Stopped",
		},
		{
			name:       "empty output stays unknown",
			output:     "",
			wantStatus: "Unknown",
		},
		{
			name:       "malformed PID is ignored",
			output:     "Active: active (running)\nMain PID: abc (squid)\n",
			wantStatus: "Running",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mem := newMemExecutor()
			mem.runFn = func(name string, args ...string) (string, error) {
				return tc.output, tc.runErr
			}
			got := FetchSystemStatsWithExecutor(mem)
			if got.Status != tc.wantStatus {
				t.Errorf("Status = %q, want %q", got.Status, tc.wantStatus)
			}
			if got.PID != tc.wantPID {
				t.Errorf("PID = %d, want %d", got.PID, tc.wantPID)
			}
			if len(mem.commands) != 1 || mem.commands[0][0] != "systemctl" ||
				len(mem.commands[0]) != 3 || mem.commands[0][1] != "status" || mem.commands[0][2] != "squid" {
				t.Errorf("commands = %v, want [[systemctl status squid]]", mem.commands)
			}
		})
	}
}

// --- conf.go ---

func TestACLManagerWithStubExecutor(t *testing.T) {
	const aclPath = "/etc/squid/blocked.acl"
	const metaPath = aclPath + ".meta.json"

	t.Run("add, list and remove", func(t *testing.T) {
		mem := newMemExecutor()
		mgr := NewACLManagerWithExecutor(aclPath, mem)

		if err := mgr.AddIP("10.0.0.1"); err != nil {
			t.Fatalf("AddIP: %v", err)
		}
		if err := mgr.AddIP("10.0.0.2"); err != nil {
			t.Fatalf("AddIP: %v", err)
		}
		if err := mgr.AddIP("10.0.0.1"); err == nil {
			t.Fatal("duplicate AddIP should fail")
		}
		if err := mgr.AddIP("not-an-ip"); err == nil {
			t.Fatal("invalid AddIP should fail")
		}

		ips, err := mgr.LoadIPs()
		if err != nil {
			t.Fatalf("LoadIPs: %v", err)
		}
		if len(ips) != 2 || ips[0] != "10.0.0.1" || ips[1] != "10.0.0.2" {
			t.Errorf("LoadIPs = %v, want [10.0.0.1 10.0.0.2]", ips)
		}

		if err := mgr.RemoveIP("10.0.0.1"); err != nil {
			t.Fatalf("RemoveIP: %v", err)
		}
		ips, _ = mgr.LoadIPs()
		if len(ips) != 1 || ips[0] != "10.0.0.2" {
			t.Errorf("LoadIPs after remove = %v, want [10.0.0.2]", ips)
		}
		if err := mgr.RemoveIP("10.9.9.9"); err == nil {
			t.Fatal("removing absent IP should fail")
		}

		meta := string(mem.files[metaPath])
		if strings.Contains(meta, "10.0.0.1") || !strings.Contains(meta, "10.0.0.2") {
			t.Errorf("meta = %s, want only 10.0.0.2", meta)
		}
	})

	t.Run("load ignores comments and blank lines", func(t *testing.T) {
		mem := newMemExecutor()
		mem.files[aclPath] = []byte("# comment\n\n10.0.0.1\n  \n10.0.0.2\n")
		mgr := NewACLManagerWithExecutor(aclPath, mem)
		ips, err := mgr.LoadIPs()
		if err != nil {
			t.Fatalf("LoadIPs: %v", err)
		}
		if len(ips) != 2 || ips[0] != "10.0.0.1" || ips[1] != "10.0.0.2" {
			t.Errorf("LoadIPs = %v, want [10.0.0.1 10.0.0.2]", ips)
		}
	})

	t.Run("missing ACL returns empty", func(t *testing.T) {
		mgr := NewACLManagerWithExecutor(aclPath, newMemExecutor())
		ips, err := mgr.LoadIPs()
		if err != nil {
			t.Fatalf("LoadIPs: %v", err)
		}
		if len(ips) != 0 {
			t.Errorf("LoadIPs = %v, want empty", ips)
		}
	})

	t.Run("remove IP whose meta entry is absent succeeds", func(t *testing.T) {
		mem := newMemExecutor()
		mem.files[aclPath] = []byte("10.0.0.9\n")
		mgr := NewACLManagerWithExecutor(aclPath, mem)
		if err := mgr.RemoveIP("10.0.0.9"); err != nil {
			t.Fatalf("RemoveIP: %v", err)
		}
		if len(mem.files[aclPath]) != 0 {
			t.Errorf("ACL = %q, want empty", mem.files[aclPath])
		}
		if _, ok := mem.files[metaPath]; ok {
			t.Errorf("sidecar should not be rewritten when entry absent")
		}
	})

	t.Run("AddIP propagates load/write/meta errors", func(t *testing.T) {
		sentinel := errors.New("io failed")

		mem := newMemExecutor()
		mem.readErrs = map[string]error{aclPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).AddIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("ACL read error: err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.writeErrs = map[string]error{aclPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).AddIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("ACL write error: err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.readErrs = map[string]error{metaPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).AddIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("meta read error: err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.files[metaPath] = []byte("{not json")
		if err := NewACLManagerWithExecutor(aclPath, mem).AddIP("10.0.0.1"); err == nil {
			t.Error("malformed sidecar JSON should error")
		}

		mem = newMemExecutor()
		mem.writeErrs = map[string]error{metaPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).AddIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("meta write error: err = %v, want %v", err, sentinel)
		}
	})

	t.Run("RemoveIP propagates errors", func(t *testing.T) {
		sentinel := errors.New("io failed")

		mem := newMemExecutor()
		mem.readErrs = map[string]error{aclPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).RemoveIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("ACL read error: err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.files[aclPath] = []byte("10.0.0.1\n")
		mem.writeErrs = map[string]error{aclPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).RemoveIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("ACL write error: err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.files[aclPath] = []byte("10.0.0.1\n")
		mem.readErrs = map[string]error{metaPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).RemoveIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("meta read error: err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.files[aclPath] = []byte("10.0.0.1\n")
		mem.files[metaPath] = []byte(`{"10.0.0.1":{"type":"Permanent"}}`)
		mem.writeErrs = map[string]error{metaPath: sentinel}
		if err := NewACLManagerWithExecutor(aclPath, mem).RemoveIP("10.0.0.1"); !errors.Is(err, sentinel) {
			t.Errorf("meta write error: err = %v, want %v", err, sentinel)
		}
	})

	t.Run("LoadIPs propagates read and scanner errors", func(t *testing.T) {
		sentinel := errors.New("read failed")
		mem := newMemExecutor()
		mem.readErrs = map[string]error{aclPath: sentinel}
		if _, err := NewACLManagerWithExecutor(aclPath, mem).LoadIPs(); !errors.Is(err, sentinel) {
			t.Errorf("err = %v, want %v", err, sentinel)
		}

		mem = newMemExecutor()
		mem.files[aclPath] = []byte(strings.Repeat("a", 70*1024) + "\n")
		if _, err := NewACLManagerWithExecutor(aclPath, mem).LoadIPs(); err == nil {
			t.Error("oversized ACL line should surface a scanner error")
		}
	})
}
