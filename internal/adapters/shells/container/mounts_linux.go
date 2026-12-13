package container

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const runtimeLeavesOutSubmounts = true

func mountPoints() ([]string, error) {
	return mountInfoPoints("/proc/self/mountinfo")
}

func mountInfoPoints(file string) (_ []string, err error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("read the mount table: %w", err)
	}
	defer closeRead(f, &err)
	var points []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			continue
		}
		points = append(points, unescapeMount(fields[4]))
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read the mount table: %w", err)
	}
	return points, nil
}

func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
