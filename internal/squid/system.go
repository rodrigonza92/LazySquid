package squid

import (
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

// SystemStats holds the Squid service status, PID, CPU, and RAM.
type SystemStats struct {
	Status     string // "Running", "Stopped", "Error"
	PID        int32
	CPUPercent float64
	RAMMB      float64
	// CPUAvailable/RAMAvailable report whether gopsutil actually returned a
	// sample; a real 0 value is distinct from an unavailable one.
	CPUAvailable bool
	RAMAvailable bool
}

// FetchSystemStats collects Squid service status, CPU, and RAM locally.
func FetchSystemStats() *SystemStats {
	return FetchSystemStatsWithExecutor(NewLocalExecutor())
}

// FetchSystemStatsWithExecutor collects Squid service status using the given executor.
// CPU and RAM via gopsutil only work locally — for remote executors they show as 0 / [N/A].
func FetchSystemStatsWithExecutor(exec Executor) *SystemStats {
	s := &SystemStats{Status: "Unknown"}

	// Get service status
	output, err := exec.RunCommand("systemctl", "status", "squid")
	if err == nil {
		// Check for "active (running)" in output
		for _, line := range strings.Split(string(output), "\n") {
			if strings.Contains(line, "Active:") {
				if strings.Contains(line, "active (running)") {
					s.Status = "Running"
				} else if strings.Contains(line, "inactive") || strings.Contains(line, "dead") {
					s.Status = "Stopped"
				} else {
					s.Status = "Error"
				}
			}
			// Extract PID from "Main PID: 1234 (squid)"
			if strings.Contains(line, "Main PID:") {
				parts := strings.Fields(line)
				for i, p := range parts {
					if p == "PID:" && i+1 < len(parts) {
						if pid, err := strconv.ParseInt(parts[i+1], 10, 32); err == nil {
							s.PID = int32(pid)
						}
					}
				}
			}
		}
	} else {
		s.Status = "Stopped"
	}

	// Get CPU and RAM via gopsutil if we have a PID (local only).
	if s.PID > 0 {
		p, err := process.NewProcess(s.PID)
		if err == nil {
			if cpu, err := p.CPUPercent(); err == nil {
				s.CPUPercent = cpu
				s.CPUAvailable = true
			}
			if mem, err := p.MemoryInfo(); err == nil && mem != nil {
				s.RAMMB = float64(mem.RSS) / 1024 / 1024 // bytes to MB
				s.RAMAvailable = true
			}
		}
	}

	return s
}
