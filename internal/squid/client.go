package squid

import (
	"bufio"
	"strconv"
	"strings"
)

// Metrics holds the key performance indicators parsed from squidclient mgr:info.
type Metrics struct {
	HitRatio   float64 // Request Hit Ratio (%)
	ReqPerSec  float64 // HTTP Requests per sec
	CPUPercent float64 // CPU Usage (%)
	RAMMB      float64 // Resident Memory (MB)
}

// FetchMgrInfo runs squidclient mgr:info locally.
func FetchMgrInfo() (*Metrics, error) {
	return FetchMgrInfoWithExecutor(NewLocalExecutor())
}

// FetchMgrInfoWithExecutor runs squidclient mgr:info using the given executor.
func FetchMgrInfoWithExecutor(exec Executor) (*Metrics, error) {
	output, err := exec.RunCommand("squidclient", "mgr:info")
	if err != nil {
		return nil, err
	}
	return parseMgrInfo(output), nil
}

func parseMgrInfo(output string) *Metrics {
	m := &Metrics{}
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := scanner.Text()
		// Remove tabs
		line = strings.ReplaceAll(line, "\t", " ")
		// Collapse spaces
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}

		joined := strings.Join(fields, " ")

		switch {
		case strings.HasPrefix(joined, "Hits as % of all requests:"):
			// Format: "Hits as % of all requests: 5min: 1.2%, 60min: 3.0%"
			parts := strings.SplitN(joined, ":", 2)
			if len(parts) == 2 {
				valStr := strings.TrimSpace(parts[1]) // "5min: 1.2%, 60min: 3.0%"
				// Take the 5min value (before first comma)
				if idx := strings.Index(valStr, ","); idx > 0 {
					valStr = valStr[:idx]
				}
				// Extract the number after the last colon: "5min: 1.2%"
				sub := strings.Split(valStr, ":")
				valStr = strings.TrimSpace(sub[len(sub)-1])
				valStr = strings.TrimSuffix(valStr, "%")
				if v, err := strconv.ParseFloat(valStr, 64); err == nil {
					m.HitRatio = v
				}
			}

		case strings.HasPrefix(joined, "Average HTTP requests per minute since start:"):
			// Format: "Average HTTP requests per minute since start: 253.5"
			parts := strings.SplitN(joined, ":", 2)
			if len(parts) == 2 {
				valStr := strings.TrimSpace(parts[1])
				if v, err := strconv.ParseFloat(valStr, 64); err == nil {
					m.ReqPerSec = v / 60 // Convert per-minute to per-second
				}
			}

		case strings.HasPrefix(joined, "CPU Usage, 5 minute avg:"):
			// Format: "CPU Usage, 5 minute avg: 3.03%"
			parts := strings.SplitN(joined, ":", 2)
			if len(parts) == 2 {
				valStr := strings.TrimSpace(parts[1])
				valStr = strings.TrimSuffix(valStr, "%")
				if v, err := strconv.ParseFloat(valStr, 64); err == nil {
					m.CPUPercent = v
				}
			}

		case strings.HasPrefix(joined, "Maximum Resident Size:"):
			// Format: "Maximum Resident Size: 5620432 KB"
			parts := strings.SplitN(joined, ":", 2)
			if len(parts) == 2 {
				valStr := strings.TrimSpace(parts[1])
				// Expect "XXXX KB"
				fields := strings.Fields(valStr)
				if len(fields) >= 2 && fields[len(fields)-1] == "KB" {
					kbStr := fields[len(fields)-2]
					if kb, err := strconv.ParseFloat(kbStr, 64); err == nil {
						m.RAMMB = kb / 1024
					}
				}
			}
		}
	}
	return m
}
