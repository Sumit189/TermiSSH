package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type HostEntry struct {
	Alias        string
	HostName     string
	User         string
	Port         string
	IdentityFile string
	RawOptions   map[string]string
}

func (h HostEntry) Destination() string {
	host := h.HostName
	if host == "" {
		host = h.Alias
	}
	if h.User != "" && host != "" {
		return h.User + "@" + host
	}
	return host
}

func (h HostEntry) Match(query string) bool {
	return h.SearchScore(query) > 0
}

func (h HostEntry) SearchScore(query string) int {
	tokens := searchTokens(query)
	if len(tokens) == 0 {
		return 1
	}
	fields := h.searchFields()
	total := 0
	for _, token := range tokens {
		best := 0
		for idx, field := range fields {
			score := fieldScore(token, field)
			if idx == 0 {
				score *= 3
			} else if idx < 4 {
				score *= 2
			}
			if score > best {
				best = score
			}
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	return total
}

func (h HostEntry) searchFields() []string {
	fields := []string{h.Alias, h.HostName, h.User, h.Destination(), h.Port, h.IdentityFile}
	keys := make([]string, 0, len(h.RawOptions))
	for key := range h.RawOptions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fields = append(fields, key, h.RawOptions[key])
	}
	return fields
}

func searchTokens(query string) []string {
	normalized := normalizeSearch(query)
	return strings.Fields(normalized)
}

func normalizeSearch(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		case r >= '0' && r <= '9':
			return r
		case r == '@' || r == '.' || r == '-' || r == '_' || r == '~' || r == '/' || r == ':':
			return r
		default:
			return ' '
		}
	}, strings.TrimSpace(value))
}

func fieldScore(token, field string) int {
	field = normalizeSearch(field)
	if field == "" {
		return 0
	}
	if field == token {
		return 50 + len(token)
	}
	if strings.HasPrefix(field, token) {
		return 40 + len(token)
	}
	if strings.Contains(field, token) {
		return 30 + len(token)
	}
	if fuzzyContains(field, token) {
		return 10 + len(token)
	}
	return 0
}

func fuzzyContains(field, token string) bool {
	if token == "" {
		return true
	}
	needle := []rune(token)
	pos := 0
	for _, r := range field {
		if r == needle[pos] {
			pos++
			if pos == len(needle) {
				return true
			}
		}
	}
	return false
}

func defaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".ssh", "config")
	}
	return filepath.Join(home, ".ssh", "config")
}

func defaultFileWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// FileWriteHelper is a callback hook that can be overridden to intercept file writes.
var FileWriteHelper func(path string, data []byte) error = defaultFileWrite

func ensureConfigFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	return file.Close()
}

func LoadHosts(path string) ([]HostEntry, error) {
	if err := ensureConfigFile(path); err != nil {
		// If creation/permissions fail but the file exists and is readable,
		// we should still try to load the hosts.
		if _, statErr := os.Stat(path); statErr == nil {
			if file, openErr := os.Open(path); openErr == nil {
				defer file.Close()
				return ParseHosts(file)
			}
		}
		// If the error is a permission denied error, and the file does not exist,
		// return an empty host list and nil error so the app starts up.
		// Sudo fallback will handle the write/folder creation when a host is added.
		if os.IsPermission(err) || strings.Contains(strings.ToLower(err.Error()), "permission denied") {
			return nil, nil
		}
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ParseHosts(file)
}

func ParseHosts(r io.Reader) ([]HostEntry, error) {
	scanner := bufio.NewScanner(r)
	var hosts []HostEntry
	var current []int

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := splitOption(line)
		if !ok {
			continue
		}
		if strings.EqualFold(key, "Host") {
			current = current[:0]
			for _, alias := range strings.Fields(value) {
				if strings.ContainsAny(alias, "*?!") {
					continue
				}
				hosts = append(hosts, HostEntry{
					Alias:      alias,
					RawOptions: make(map[string]string),
				})
				current = append(current, len(hosts)-1)
			}
			continue
		}
		if len(current) == 0 {
			continue
		}
		for _, idx := range current {
			hosts[idx].RawOptions[key] = value
			switch strings.ToLower(key) {
			case "hostname":
				hosts[idx].HostName = value
			case "user":
				hosts[idx].User = value
			case "port":
				hosts[idx].Port = value
			case "identityfile":
				hosts[idx].IdentityFile = value
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	sort.SliceStable(hosts, func(i, j int) bool {
		return strings.ToLower(hosts[i].Alias) < strings.ToLower(hosts[j].Alias)
	})
	return hosts, nil
}

func splitOption(line string) (string, string, bool) {
	if before, after, ok := strings.Cut(line, "="); ok {
		key := strings.TrimSpace(before)
		value := strings.TrimSpace(after)
		return key, value, key != ""
	}
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return "", "", false
	}
	return parts[0], strings.Join(parts[1:], " "), true
}

func AppendHost(path string, host HostEntry) error {
	if err := validateHost(host); err != nil {
		return err
	}
	var data []byte
	var err error
	if _, statErr := os.Stat(path); statErr == nil {
		data, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	}

	content := string(data)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += formatHost(host)

	return FileWriteHelper(path, []byte(content))
}

func UpdateHost(path, oldAlias string, host HostEntry) error {
	if err := validateHost(host); err != nil {
		return err
	}
	return rewriteHost(path, oldAlias, &host)
}

func DeleteHost(path, alias string) error {
	if strings.TrimSpace(alias) == "" {
		return fmt.Errorf("alias is required")
	}
	return rewriteHost(path, alias, nil)
}

func rewriteHost(path, alias string, replacement *HostEntry) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("host %q not found", alias)
		}
		return err
	}
	blocks := splitConfigBlocks(string(data))
	changed := false
	for i, block := range blocks {
		header, ok := hostHeader(block)
		if !ok {
			continue
		}
		aliases := strings.Fields(header)
		if !containsAlias(aliases, alias) {
			continue
		}
		if len(aliases) != 1 {
			return fmt.Errorf("cannot edit/delete %q because it shares a Host block", alias)
		}
		if replacement == nil {
			blocks = append(blocks[:i], blocks[i+1:]...)
		} else {
			blocks[i] = formatHost(*replacement)
		}
		changed = true
		break
	}
	if !changed {
		return fmt.Errorf("host %q not found", alias)
	}
	output := strings.TrimRight(strings.Join(blocks, "\n"), "\n")
	if output != "" {
		output += "\n"
	}
	return FileWriteHelper(path, []byte(output))
}

func splitConfigBlocks(config string) []string {
	lines := strings.Split(config, "\n")
	var blocks []string
	var current []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), "host ") && len(current) > 0 {
			blocks = append(blocks, strings.TrimRight(strings.Join(current, "\n"), "\n"))
			current = nil
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		block := strings.TrimRight(strings.Join(current, "\n"), "\n")
		if strings.TrimSpace(block) != "" {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

func hostHeader(block string) (string, bool) {
	scanner := bufio.NewScanner(strings.NewReader(block))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := splitOption(line)
		if ok && strings.EqualFold(key, "Host") {
			return value, true
		}
		return "", false
	}
	return "", false
}

func containsAlias(aliases []string, alias string) bool {
	for _, candidate := range aliases {
		if candidate == alias {
			return true
		}
	}
	return false
}

func validateHost(host HostEntry) error {
	if strings.TrimSpace(host.Alias) == "" {
		return fmt.Errorf("alias is required")
	}
	if strings.ContainsAny(host.Alias, " \t\r\n") {
		return fmt.Errorf("alias cannot contain whitespace")
	}
	if strings.TrimSpace(host.HostName) == "" {
		return fmt.Errorf("host name is required")
	}
	if host.Port != "" {
		port, err := strconv.Atoi(host.Port)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("port must be 1-65535")
		}
	}
	return nil
}

func formatHost(host HostEntry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n", strings.TrimSpace(host.Alias))
	fmt.Fprintf(&b, "  HostName %s\n", strings.TrimSpace(host.HostName))
	if strings.TrimSpace(host.User) != "" {
		fmt.Fprintf(&b, "  User %s\n", strings.TrimSpace(host.User))
	}
	if strings.TrimSpace(host.Port) != "" {
		fmt.Fprintf(&b, "  Port %s\n", strings.TrimSpace(host.Port))
	}
	if strings.TrimSpace(host.IdentityFile) != "" {
		fmt.Fprintf(&b, "  IdentityFile %s\n", strings.TrimSpace(host.IdentityFile))
	}

	// Format all extra options alphabetically
	var keys []string
	for k := range host.RawOptions {
		kl := strings.ToLower(k)
		if kl == "hostname" || kl == "user" || kl == "port" || kl == "identityfile" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "  %s %s\n", k, host.RawOptions[k])
	}

	return b.String()
}

func parseExtraOptions(input string) map[string]string {
	opts := make(map[string]string)
	pairs := strings.Split(input, ";")
	for _, pair := range pairs {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		before, after, ok := strings.Cut(pair, "=")
		if ok {
			k := strings.TrimSpace(before)
			v := strings.TrimSpace(after)
			if k != "" && v != "" {
				opts[k] = v
			}
		}
	}
	return opts
}

func formatExtraOptions(opts map[string]string) string {
	var parts []string
	var keys []string
	for k := range opts {
		kl := strings.ToLower(k)
		if kl == "hostname" || kl == "user" || kl == "port" || kl == "identityfile" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, opts[k]))
	}
	return strings.Join(parts, "; ")
}
