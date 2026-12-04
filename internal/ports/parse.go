package ports

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// MinPort is the lowest valid TCP port number.
	MinPort = 1
	// MaxPort is the highest valid TCP port number.
	MaxPort = 65535
)

// Parse parses a port specification string (such as "80", "22,80,443",
// "1-1024", or mixed forms like "22,80,8000-8100") into a sorted,
// deduplicated slice of valid TCP port numbers.
func Parse(spec string) ([]int, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, errors.New("port specification cannot be empty")
	}

	seen := make(map[int]struct{})
	tokens := strings.Split(trimmed, ",")

	for _, rawToken := range tokens {
		token := strings.TrimSpace(rawToken)
		if token == "" {
			return nil, fmt.Errorf("invalid port specification %q: empty port entry", spec)
		}

		if strings.Contains(token, "-") {
			if err := addRange(token, seen); err != nil {
				return nil, err
			}
			continue
		}

		port, err := parsePort(token)
		if err != nil {
			return nil, err
		}
		seen[port] = struct{}{}
	}

	result := make([]int, 0, len(seen))
	for port := range seen {
		result = append(result, port)
	}
	slices.Sort(result)

	return result, nil
}

func addRange(token string, seen map[int]struct{}) error {
	bounds := strings.Split(token, "-")
	if len(bounds) != 2 {
		return fmt.Errorf("invalid port range %q: expected start-end", token)
	}

	startStr := strings.TrimSpace(bounds[0])
	endStr := strings.TrimSpace(bounds[1])
	if startStr == "" || endStr == "" {
		return fmt.Errorf("invalid port range %q: expected start-end", token)
	}

	start, err := parsePort(startStr)
	if err != nil {
		return fmt.Errorf("invalid port range %q: %w", token, err)
	}

	end, err := parsePort(endStr)
	if err != nil {
		return fmt.Errorf("invalid port range %q: %w", token, err)
	}

	if start > end {
		return fmt.Errorf("invalid port range %q: start port %d exceeds end port %d", token, start, end)
	}

	for port := start; port <= end; port++ {
		seen[port] = struct{}{}
	}

	return nil
}

func parsePort(raw string) (int, error) {
	port, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid port %q: must be an integer", raw)
	}
	if port < MinPort || port > MaxPort {
		return 0, fmt.Errorf("port %d out of range: must be between %d and %d", port, MinPort, MaxPort)
	}
	return port, nil
}
