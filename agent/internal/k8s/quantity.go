package k8s

import (
	"math"
	"strconv"
	"strings"
)

// parseCPUMilli 解析 Kubernetes CPU 数量字符串为毫核（millicores）。
// 支持整数（"4"）、小数（"0.5"）、毫核（"250m"）、微核（"500u"）、纳核（"125000000n"，metrics-server 常见）。
func parseCPUMilli(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	switch {
	case strings.HasSuffix(s, "n"):
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "n"), 64)
		if err != nil {
			return 0
		}
		return int64(math.Round(v / 1e6))
	case strings.HasSuffix(s, "u"):
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "u"), 64)
		if err != nil {
			return 0
		}
		return int64(math.Round(v / 1e3))
	case strings.HasSuffix(s, "m"):
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "m"), 64)
		if err != nil {
			return 0
		}
		return int64(math.Round(v))
	default:
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0
		}
		return int64(math.Round(v * 1000))
	}
}

// parseMemoryBytes 解析 Kubernetes 内存/容量字符串为字节数。
// 支持二进制单位（Ki/Mi/Gi/Ti/Pi）与十进制单位（k/M/G/T/P）及纯字节数。
func parseMemoryBytes(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	suffixes := []struct {
		suffix string
		mult   float64
	}{
		{"Ki", 1024},
		{"Mi", 1024 * 1024},
		{"Gi", 1024 * 1024 * 1024},
		{"Ti", 1024 * 1024 * 1024 * 1024},
		{"Pi", 1024 * 1024 * 1024 * 1024 * 1024},
		{"k", 1e3},
		{"M", 1e6},
		{"G", 1e9},
		{"T", 1e12},
		{"P", 1e15},
	}
	for _, item := range suffixes {
		if strings.HasSuffix(s, item.suffix) {
			v, err := strconv.ParseFloat(strings.TrimSuffix(s, item.suffix), 64)
			if err != nil {
				return 0
			}
			return int64(math.Round(v * item.mult))
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int64(math.Round(v))
}
