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
	Tags         []string
	RawOptions   map[string]string
}

// Tags live in the Host block as a "#tags: work, db" comment. ssh ignores
// comments, so grouping travels with the config file itself — no sidecar to
// lose, and it survives being synced or committed with your dotfiles.
const tagPrefix = "#tags:"

func parseTagComment(line string) ([]string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "#") {
		return nil, false
	}
	body := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
	if !strings.HasPrefix(strings.ToLower(body), "tags:") {
		return nil, false
	}
	return splitTags(body[len("tags:"):]), true
}

func splitTags(value string) []string {
	var tags []string
	seen := make(map[string]bool)
	for _, tag := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag != "" && !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	sort.Strings(tags)
	return tags
}

func formatTags(tags []string) string {
	return tagPrefix + " " + strings.Join(tags, ", ")
}

func (h HostEntry) HasTag(tag string) bool {
	for _, candidate := range h.Tags {
		if candidate == tag {
			return true
		}
	}
	return false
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
	// A "#tag" token is an exact filter, not fuzzy text: "#prod" must never
	// match a host merely because its name contains those letters.
	var tokens []string
	for _, token := range strings.Fields(strings.TrimSpace(query)) {
		if tag := strings.ToLower(strings.TrimPrefix(token, "#")); strings.HasPrefix(token, "#") && tag != "" {
			if !h.HasTag(tag) {
				return 0
			}
			continue
		}
		tokens = append(tokens, searchTokens(token)...)
	}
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
	fields = append(fields, h.Tags...)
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

// atomicWrite replaces path via a temp file + rename, so an interrupted or
// failed write can never truncate the original. Existing permissions are kept.
// resolveTarget follows symlinks so a write lands on the real file. Renaming a
// temp file onto a symlink would replace the link itself — silently detaching a
// config that is symlinked into a dotfiles repo and dropping the edit.
func resolveTarget(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path // does not exist yet: we are creating it
}

func atomicWrite(path string, data []byte) error {
	path = resolveTarget(path)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".termissh-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// writeConfig keeps a copy of the previous ssh config next to it before
// replacing it, so a bad edit is always recoverable.
func writeConfig(path string, data []byte) error {
	path = resolveTarget(path) // keep the backup beside the real file
	if old, err := os.ReadFile(path); err == nil {
		_ = os.WriteFile(path+".termissh.bak", old, 0o600)
	}
	return atomicWrite(path, data)
}

// LoadHosts reads the config. A missing file is not an error; it is just an
// empty host list. Reading never creates or modifies anything.
func LoadHosts(path string) ([]HostEntry, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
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
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if tags, ok := parseTagComment(line); ok {
				for _, idx := range current {
					hosts[idx].Tags = tags
				}
			}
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
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	content := string(data)
	for _, sep := range []string{"\n", "\n\n"} { // blank line between blocks
		if len(content) > 0 && !strings.HasSuffix(content, sep) {
			content += "\n"
		}
	}
	content += formatHost(host)

	return writeConfig(path, []byte(content))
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
			blocks[i] = applyHost(block, *replacement)
		}
		changed = true
		break
	}
	if !changed {
		return fmt.Errorf("host %q not found", alias)
	}
	output := strings.Join(blocks, "\n")
	if output != "" && !strings.HasSuffix(output, "\n") {
		output += "\n"
	}
	return writeConfig(path, []byte(output))
}

// splitConfigBlocks partitions the file so that strings.Join(blocks, "\n")
// reproduces it byte for byte: untouched blocks stay exactly as the user wrote
// them, blank lines and all.
func splitConfigBlocks(config string) []string {
	var blocks []string
	var current []string
	for _, line := range strings.Split(config, "\n") {
		if startsBlock(line) && len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		blocks = append(blocks, strings.Join(current, "\n"))
	}
	return blocks
}

// startsBlock reports whether a line opens a new section. Match counts: its
// directives belong to it, not to the Host block above it.
func startsBlock(line string) bool {
	key, _, ok := directive(line)
	return ok && (strings.EqualFold(key, "Host") || strings.EqualFold(key, "Match"))
}

// directive parses a config line, skipping blanks and comments.
func directive(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	return splitOption(trimmed)
}

// applyHost edits an existing block in place. Only directives the editor
// actually manages are touched; comments, indentation, ordering and repeated
// directives (multiple IdentityFile, LocalForward, ...) are left alone.
func applyHost(block string, host HostEntry) string {
	label := map[string]string{"host": "Host", "hostname": "HostName", "user": "User", "port": "Port", "identityfile": "IdentityFile"}
	want := map[string]string{
		"host":         host.Alias,
		"hostname":     host.HostName,
		"user":         host.User,
		"port":         host.Port,
		"identityfile": host.IdentityFile,
	}
	extras := make([]string, 0, len(host.RawOptions))
	for k, v := range host.RawOptions {
		lk := strings.ToLower(k)
		if _, known := label[lk]; known {
			continue
		}
		label[lk], want[lk] = k, v
		extras = append(extras, lk)
	}
	sort.Strings(extras)

	// What the block says today (last value wins, matching ParseHosts and so
	// matching what the editor showed the user).
	have := make(map[string]string)
	for _, line := range strings.Split(block, "\n") {
		if key, value, ok := directive(line); ok {
			have[strings.ToLower(key)] = value
		}
	}

	rewritten := make(map[string]bool)
	pad, insert, taggedLine := "  ", -1, false
	var out []string
	for _, line := range strings.Split(block, "\n") {
		if _, isTags := parseTagComment(line); isTags {
			taggedLine = true
			if len(host.Tags) > 0 {
				out = append(out, line[:len(line)-len(strings.TrimLeft(line, " \t"))]+formatTags(host.Tags))
				insert = len(out)
			}
			continue // no tags left: drop the comment
		}
		key, _, ok := directive(line)
		if !ok {
			out = append(out, line)
			continue
		}
		lk := strings.ToLower(key)
		value, managed := want[lk]
		value = strings.TrimSpace(value)
		if managed && value == have[lk] {
			out = append(out, line) // untouched: keep the user's exact line
			insert = len(out)
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		if lk != "host" && indent != "" {
			pad = indent
		}
		// Dropped: an option the user removed, a field they cleared, or a
		// duplicate of a directive whose single edited value now replaces it.
		if !managed || value == "" || rewritten[lk] {
			continue
		}
		rewritten[lk] = true
		out = append(out, indent+label[lk]+" "+value)
		insert = len(out) // new directives go after the block's last one
	}

	// Anything the block never had, in a stable order.
	var added []string
	if !taggedLine && len(host.Tags) > 0 {
		added = append(added, pad+formatTags(host.Tags))
	}
	for _, lk := range append([]string{"hostname", "user", "port", "identityfile"}, extras...) {
		if _, present := have[lk]; present || strings.TrimSpace(want[lk]) == "" {
			continue
		}
		added = append(added, pad+label[lk]+" "+strings.TrimSpace(want[lk]))
	}
	if len(added) == 0 {
		return strings.Join(out, "\n")
	}
	if insert < 0 {
		insert = len(out)
	}
	merged := append([]string{}, out[:insert]...)
	merged = append(merged, added...)
	merged = append(merged, out[insert:]...)
	return strings.Join(merged, "\n")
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
	if len(host.Tags) > 0 {
		fmt.Fprintf(&b, "  %s\n", formatTags(host.Tags))
	}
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
