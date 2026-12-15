package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rodrigonza92/LazySquid/internal/squid"
)

type metricsStubExecutor struct {
	mgrOutput string
	mgrErr    error
	sysOutput string
	sysErr    error
}

func (e *metricsStubExecutor) RunCommand(name string, args ...string) (string, error) {
	if name == "squidclient" {
		return e.mgrOutput, e.mgrErr
	}
	return e.sysOutput, e.sysErr
}

func (e *metricsStubExecutor) ReadFile(string) ([]byte, error) { return nil, squid.ErrFileNotFound }
func (e *metricsStubExecutor) WriteFile(string, []byte) error  { return nil }
func (e *metricsStubExecutor) TailFile(context.Context, string) (<-chan []byte, error) {
	ch := make(chan []byte)
	close(ch)
	return ch, nil
}
func (e *metricsStubExecutor) DroppedLines() int64 { return 0 }
func (e *metricsStubExecutor) Close() error        { return nil }

func TestUpdateSquidMetricsMsgPreservesAvailability(t *testing.T) {
	m := minimalModel()
	res, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = res.(Model)
	res, _ = m.Update(SquidMetricsMsg{
		Status:             "Running",
		PID:                123,
		HitRatio:           0,
		ReqPerSec:          0,
		HitRatioAvailable:  true,
		ReqPerSecAvailable: true,
		CPUAvailable:       false,
		RAMAvailable:       false,
	})
	m = res.(Model)
	if !m.squidMetrics.hitRatioAvailable || !m.squidMetrics.reqPerSecAvailable {
		t.Errorf("availability flags not copied into model: %+v", m.squidMetrics)
	}
	if m.squidMetrics.cpuAvailable || m.squidMetrics.ramAvailable {
		t.Errorf("unavailable flags should stay false: %+v", m.squidMetrics)
	}
	view := m.View().Content
	if !strings.Contains(view, "0.0%") {
		t.Errorf("real zero hit ratio should render 0.0%%, got view:\n%s", view)
	}
	if got := strings.Count(view, "[N/A]"); got != 2 {
		t.Errorf("unavailable CPU/RAM should render [N/A] twice, got %d", got)
	}
}

func TestCollectMetricsAvailability(t *testing.T) {
	t.Run("successful fetch marks metrics available even at zero", func(t *testing.T) {
		e := &metricsStubExecutor{
			mgrOutput: "Hits as % of all requests: 5min: 0.0%, 60min: 0.0%\n" +
				"Average HTTP requests per minute since start: 0.0\n" +
				"CPU Usage, 5 minute avg: 0.0%\n" +
				"Maximum Resident Size: 0 KB\n",
			sysOutput: "Active: active (running)\n",
		}
		msg := Model{executor: e}.collectMetrics()
		if !msg.HitRatioAvailable || !msg.ReqPerSecAvailable || !msg.CPUAvailable || !msg.RAMAvailable {
			t.Errorf("all fetched metrics should be available: %+v", msg)
		}
		if msg.HitRatio != 0 || msg.ReqPerSec != 0 || msg.CPUPercent != 0 || msg.RAMMB != 0 {
			t.Errorf("zero values should be preserved: %+v", msg)
		}
	})

	t.Run("failed mgr fetch leaves metrics unavailable", func(t *testing.T) {
		e := &metricsStubExecutor{
			mgrErr:    errors.New("squidclient missing"),
			sysOutput: "Active: active (running)\n",
		}
		msg := Model{executor: e}.collectMetrics()
		if msg.HitRatioAvailable || msg.ReqPerSecAvailable || msg.CPUAvailable || msg.RAMAvailable {
			t.Errorf("failed mgr fetch should leave all availability false: %+v", msg)
		}
		if msg.Status != "Running" {
			t.Errorf("Status = %q, want Running", msg.Status)
		}
	})
}
