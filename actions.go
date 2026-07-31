package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TermiSSH manages ~/.ssh/config and hands the connection to ssh. It is not an
// ssh client: no sessions, no transfers, no tunnels. Find a host, connect, or
// edit the entry.

func defaultHistoryPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), ".termissh-history")
}

// History exists for one reason: the hosts you actually use should be the ones
// you see first.
func LoadHistory(path string) (map[string]time.Time, error) {
	history := make(map[string]time.Time)
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return history, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		alias, stamp, ok := strings.Cut(scanner.Text(), "\t")
		if !ok {
			continue
		}
		if secs, err := strconv.ParseInt(strings.TrimSpace(stamp), 10, 64); err == nil {
			history[strings.TrimSpace(alias)] = time.Unix(secs, 0)
		}
	}
	return history, scanner.Err()
}

func SaveHistory(path string, history map[string]time.Time) error {
	aliases := make([]string, 0, len(history))
	for alias := range history {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)

	var b strings.Builder
	for _, alias := range aliases {
		fmt.Fprintf(&b, "%s\t%d\n", alias, history[alias].Unix())
	}
	return atomicWrite(path, []byte(b.String()))
}

func lastUsed(at time.Time) string {
	if at.IsZero() {
		return "never"
	}
	since := time.Since(at)
	switch {
	case since < time.Minute:
		return "just now"
	case since < time.Hour:
		return fmt.Sprintf("%dm ago", int(since.Minutes()))
	case since < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(since.Hours()))
	case since < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(since.Hours()/24))
	}
	return at.Format("2006-01-02")
}

func (a *app) recordConnection(alias string) {
	if a.history == nil {
		a.history = make(map[string]time.Time)
	}
	a.history[alias] = time.Now()
	_ = SaveHistory(a.historyPath, a.history)
}

// sshTarget is the alias whenever there is a Host block for it, so the user's
// own ssh config (ProxyJump, forwards, keys, options) always applies.
func sshTarget(host HostEntry) string {
	if strings.TrimSpace(host.Alias) != "" {
		return host.Alias
	}
	return host.Destination()
}

// editTags is a one-field edit, so it gets a prompt instead of the whole form.
func (a *app) editTags() {
	host := a.selectedHost()
	if host == nil {
		return
	}
	value, ok := a.promptText("Tags for "+host.Alias, "Comma separated", strings.Join(host.Tags, ", "))
	if !ok {
		a.message = "tags unchanged"
		return
	}
	updated := *host
	updated.Tags = splitTags(value)
	if err := UpdateHost(a.configPath, host.Alias, updated); err != nil {
		a.message = err.Error()
		return
	}
	if err := a.load(); err != nil {
		a.message = err.Error()
		return
	}
	if len(updated.Tags) == 0 {
		a.message = "cleared tags on " + host.Alias
		return
	}
	a.message = "tagged " + host.Alias + ": " + strings.Join(updated.Tags, ", ")
}

// duplicateHost opens the create form pre-filled from the selection.
func (a *app) duplicateHost() {
	host := a.selectedHost()
	if host == nil {
		return
	}
	copied := *host
	copied.Alias = uniqueAlias(host.Alias, a.hosts)
	a.startAdd()
	a.fillForm(copied)
	a.message = "duplicating " + host.Alias
}

func uniqueAlias(alias string, hosts []HostEntry) string {
	taken := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		taken[host.Alias] = true
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", alias, i)
		if !taken[candidate] {
			return candidate
		}
	}
}
