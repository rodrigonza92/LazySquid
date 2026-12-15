package panels

import (
	"strings"
	"testing"
)

func TestRenderMetricsShowsServerRow(t *testing.T) {
	data := MetricsData{
		ServerName: "proxy1 (admin@192.168.1.100)",
		Status:     "Running",
		PID:        12345,
		CPUPercent: 25.5,
		RAMMB:      128.0,
		HitRatio:   45.2,
		ReqPerSec:  12.3,
	}

	result := RenderMetrics(true, data, "Online", 60, 20)

	if !containsAny(result, "Server:") {
		t.Errorf("RenderMetrics result does not contain 'Server:'")
	}
	if !containsAny(result, "proxy1 (admin@192.168.1.100)") {
		t.Errorf("RenderMetrics result does not contain server name %q", data.ServerName)
	}
}

func TestRenderMetricsShowsServerRowLocalhost(t *testing.T) {
	data := MetricsData{
		ServerName: "localhost",
		Status:     "Running",
		PID:        12345,
	}

	result := RenderMetrics(true, data, "Online", 60, 20)

	if !containsAny(result, "Server:") {
		t.Errorf("RenderMetrics result does not contain 'Server:'")
	}
	if !containsAny(result, "localhost") {
		t.Errorf("RenderMetrics result does not contain 'localhost'")
	}
}

// containsAny checks if a substring exists in the result after stripping lipgloss style escapes.
// This is a basic check — it looks for the literal text in the ANSI-styled output.
func containsAny(s, substr string) bool {
	// Lipgloss adds ANSI escape sequences, but the text content is still present.
	// We do a simple substring check directly.
	return len(s) > 0 && contains(s, substr)
}

// contains reports whether substr is within s.
func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestRenderMetricsDistinguishesRealZeroFromUnavailable(t *testing.T) {
	zero := MetricsData{
		ServerName:         "localhost",
		CPUAvailable:       true,
		RAMAvailable:       true,
		HitRatioAvailable:  true,
		ReqPerSecAvailable: true,
	}
	out := RenderMetrics(true, zero, "Online", 60, 20)
	for _, want := range []string{"0.0%", "0 MB", "0.0"} {
		if !containsAny(out, want) {
			t.Errorf("available zero metrics should render %q, got:\n%s", want, out)
		}
	}
	if containsAny(out, "[N/A]") {
		t.Errorf("available zero metrics must not render [N/A], got:\n%s", out)
	}

	unknown := MetricsData{ServerName: "localhost"}
	out = RenderMetrics(true, unknown, "Online", 60, 20)
	if got := strings.Count(out, "[N/A]"); got != 4 {
		t.Errorf("unavailable metrics rendered [N/A] %d times, want 4", got)
	}
}
