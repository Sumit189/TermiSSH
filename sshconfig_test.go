package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseHosts(t *testing.T) {
	input := `
# comment
Host prod
  HostName 192.0.2.10
  User ubuntu
  Port 2222
  IdentityFile ~/.ssh/prod

Host *.internal
  User nobody

Host staging web
  HostName staging.example.com
  User deploy
`
	hosts, err := ParseHosts(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 3 {
		t.Fatalf("expected 3 concrete hosts, got %d: %#v", len(hosts), hosts)
	}
	if hosts[0].Alias != "prod" || hosts[0].Destination() != "ubuntu@192.0.2.10" || hosts[0].Port != "2222" {
		t.Fatalf("unexpected prod host: %#v", hosts[0])
	}
}

func TestAppendHost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	err := AppendHost(path, HostEntry{
		Alias:        "prod",
		HostName:     "192.0.2.10",
		User:         "ubuntu",
		Port:         "22",
		IdentityFile: "~/.ssh/id_ed25519",
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"Host prod", "HostName 192.0.2.10", "User ubuntu", "Port 22", "IdentityFile ~/.ssh/id_ed25519"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in config:\n%s", want, got)
		}
	}
}

func TestValidateHost(t *testing.T) {
	if err := validateHost(HostEntry{Alias: "bad alias", HostName: "example.com"}); err == nil {
		t.Fatal("expected whitespace alias to fail")
	}
	if err := validateHost(HostEntry{Alias: "prod", HostName: "example.com", Port: "70000"}); err == nil {
		t.Fatal("expected invalid port to fail")
	}
}

func TestLazySearchMatchesNameUserIPAndOptions(t *testing.T) {
	host := HostEntry{
		Alias:        "prod-db-primary",
		HostName:     "10.20.30.40",
		User:         "ubuntu",
		Port:         "2222",
		IdentityFile: "~/.ssh/prod-db",
		RawOptions: map[string]string{
			"ProxyJump": "bastion.company.net",
		},
	}

	for _, query := range []string{
		"prod db",
		"ub 10.20",
		"pdp",
		"bastion",
		"proxyjump company",
		"ubuntu@10.20",
	} {
		if !host.Match(query) {
			t.Fatalf("expected %q to match host", query)
		}
	}

	if host.Match("root staging") {
		t.Fatal("did not expect unrelated tokens to match")
	}
}

func TestFavoritesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".termissh-favorites")
	err := SaveFavorites(path, map[string]bool{
		"prod":    true,
		"ignored": false,
		"staging": true,
	})
	if err != nil {
		t.Fatal(err)
	}

	favorites, err := LoadFavorites(path)
	if err != nil {
		t.Fatal(err)
	}
	if !favorites["prod"] || !favorites["staging"] || favorites["ignored"] {
		t.Fatalf("unexpected favorites: %#v", favorites)
	}
}

func TestUpdateHostRewritesSingleHostBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	initial := `# keep this
Host prod
  HostName 192.0.2.10
  User ubuntu

Host staging
  HostName 192.0.2.20
  User deploy
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	err := UpdateHost(path, "prod", HostEntry{
		Alias:        "production",
		HostName:     "203.0.113.10",
		User:         "admin",
		Port:         "2222",
		IdentityFile: "~/.ssh/prod",
	})
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"# keep this", "Host production", "HostName 203.0.113.10", "User admin", "Port 2222", "Host staging"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in config:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Host prod\n") {
		t.Fatalf("old host block remained:\n%s", got)
	}
}

func TestDeleteHostRemovesSingleHostBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	initial := `Host prod
  HostName 192.0.2.10

Host staging
  HostName 192.0.2.20
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DeleteHost(path, "prod"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Contains(got, "Host prod") || !strings.Contains(got, "Host staging") {
		t.Fatalf("unexpected config after delete:\n%s", got)
	}
}

func TestRewriteSharedHostBlockFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	initial := `Host staging web
  HostName staging.example.com
  User deploy
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DeleteHost(path, "staging"); err == nil {
		t.Fatal("expected shared host block delete to fail")
	}
	if err := UpdateHost(path, "staging", HostEntry{Alias: "stage", HostName: "example.com"}); err == nil {
		t.Fatal("expected shared host block update to fail")
	}
}

func TestThemeSystem(t *testing.T) {
	tempThemePath := filepath.Join(t.TempDir(), ".termissh-theme")
	a := &app{
		themePath: tempThemePath,
	}

	// 1. Loading with no file should default to Dark Knight (idx 0)
	if err := a.loadTheme(); err != nil {
		t.Fatal(err)
	}
	if a.activeTheme != 0 {
		t.Fatalf("expected default theme index 0, got %d", a.activeTheme)
	}
	if Themes[a.activeTheme].Name != batTheme {
		t.Fatalf("expected default theme %s, got %s", batTheme, Themes[a.activeTheme].Name)
	}
	if tnBlue != Themes[0].Blue {
		t.Fatalf("expected blue variable to be the default theme's Blue, got %q", tnBlue)
	}

	// 2. Cycle theme
	a.cycleTheme()
	if a.activeTheme != 1 {
		t.Fatalf("expected cycled theme index 1, got %d", a.activeTheme)
	}
	if Themes[a.activeTheme].Name != "Nord" {
		t.Fatalf("expected Nord theme, got %s", Themes[a.activeTheme].Name)
	}

	// 3. Reload from file
	a2 := &app{
		themePath: tempThemePath,
	}
	if err := a2.loadTheme(); err != nil {
		t.Fatal(err)
	}
	if a2.activeTheme != 1 {
		t.Fatalf("expected loaded theme index 1, got %d", a2.activeTheme)
	}
}

// The whole point of the rewrite: editing one host must not disturb anything
// else in the file.
func TestUpdateHostPreservesRestOfConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	initial := `# global settings
Host *
  ServerAliveInterval 60

Host prod
  # jump box lives in eu-west
  HostName 192.0.2.10
  User ubuntu
  IdentityFile ~/.ssh/a
  IdentityFile ~/.ssh/b
  LocalForward 5432 db:5432

Match host bastion
  ForwardAgent yes

Host staging
	HostName 192.0.2.20
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	// Only HostName changed and Port was added; every other field comes back
	// exactly as the editor displayed it.
	if err := UpdateHost(path, "prod", HostEntry{
		Alias:        "prod",
		HostName:     "203.0.113.10",
		User:         "ubuntu",
		Port:         "2222",
		IdentityFile: "~/.ssh/b",
		RawOptions:   map[string]string{"LocalForward": "5432 db:5432"},
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		"# global settings",                                // leading comment kept
		"Host *\n  ServerAliveInterval 60",                 // untouched block kept verbatim
		"  # jump box lives in eu-west",                    // comment inside the edited block kept
		"  HostName 203.0.113.10",                          // edited
		"  Port 2222",                                      // added after Host line
		"  IdentityFile ~/.ssh/a\n  IdentityFile ~/.ssh/b", // repeated directive untouched
		"  LocalForward 5432 db:5432",                      // extra option kept
		"Match host bastion\n  ForwardAgent yes",           // Match block not swallowed
		"Host staging\n\tHostName 192.0.2.20",              // tab indentation kept
		"\n\nHost staging",                                 // blank line separators kept
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q to survive the edit:\n%s", want, got)
		}
	}
	if strings.Contains(got, "192.0.2.10") {
		t.Fatalf("old hostname remained:\n%s", got)
	}
	if backup, err := os.ReadFile(path + ".termissh.bak"); err != nil || string(backup) != initial {
		t.Fatalf("expected the original config to be backed up verbatim, got %v", err)
	}
}

// When a directive the user edited appears more than once, the single value
// they typed replaces the lot — no stale leftovers.
func TestUpdateHostReplacesEditedDuplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	initial := "Host prod\n  HostName 192.0.2.10\n  IdentityFile ~/.ssh/a\n  IdentityFile ~/.ssh/b\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateHost(path, "prod", HostEntry{
		Alias: "prod", HostName: "192.0.2.10", IdentityFile: "~/.ssh/c",
	}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if got := string(data); strings.Count(got, "IdentityFile") != 1 || !strings.Contains(got, "IdentityFile ~/.ssh/c") {
		t.Fatalf("expected exactly one edited IdentityFile:\n%s", got)
	}
}

func TestUpdateHostDropsClearedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	initial := "Host prod\n  HostName 192.0.2.10\n  User ubuntu\n  ProxyJump bastion\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	// User cleared the User field and removed the ProxyJump extra option.
	if err := UpdateHost(path, "prod", HostEntry{Alias: "prod", HostName: "192.0.2.10"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if got := string(data); strings.Contains(got, "User ") || strings.Contains(got, "ProxyJump") {
		t.Fatalf("expected cleared fields to be removed:\n%s", got)
	}
}

func TestTagsRoundTripThroughConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := AppendHost(path, HostEntry{
		Alias: "prod", HostName: "192.0.2.10", Tags: []string{"work", "db"},
	}); err != nil {
		t.Fatal(err)
	}
	hosts, err := LoadHosts(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 1 || strings.Join(hosts[0].Tags, ",") != "db,work" {
		t.Fatalf("tags did not survive the round trip: %#v", hosts)
	}

	// Retagging rewrites the comment in place, and clearing removes it.
	if err := UpdateHost(path, "prod", HostEntry{Alias: "prod", HostName: "192.0.2.10", Tags: []string{"staging"}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if got := string(data); !strings.Contains(got, "#tags: staging") || strings.Contains(got, "work") {
		t.Fatalf("expected tags to be replaced:\n%s", got)
	}
	if err := UpdateHost(path, "prod", HostEntry{Alias: "prod", HostName: "192.0.2.10"}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "#tags") {
		t.Fatalf("expected the tag comment to be removed:\n%s", data)
	}
}

func TestTagSearchIsExactNotFuzzy(t *testing.T) {
	prod := HostEntry{Alias: "prod-db", HostName: "10.0.0.1", Tags: []string{"work", "db"}}
	home := HostEntry{Alias: "workstation", HostName: "10.0.0.2"}

	if !prod.Match("#work") || !prod.Match("#db db") {
		t.Fatal("expected #tag to match a tagged host")
	}
	// "workstation" contains "work" but carries no tags: a #tag filter must
	// not fall back to fuzzy name matching.
	if home.Match("#work") {
		t.Fatal("#tag must only match real tags")
	}
	if prod.Match("#missing") {
		t.Fatal("unknown tag must match nothing")
	}
}

// A config symlinked into a dotfiles repo must keep its link and receive the
// edit at the target: an atomic rename onto the link would replace it.
func TestWriteFollowsSymlinkedConfig(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "tracked_ssh_config")
	link := filepath.Join(dir, "config")
	if err := os.WriteFile(real, []byte("Host existing\n  HostName 10.0.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	if err := AppendHost(link, HostEntry{Alias: "added", HostName: "10.0.0.2"}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced by a regular file")
	}
	tracked, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tracked), "Host added") {
		t.Fatalf("edit never reached the symlink target:\n%s", tracked)
	}
	if _, err := os.Stat(real + ".termissh.bak"); err != nil {
		t.Fatalf("backup should sit beside the real file: %v", err)
	}
}

func TestLoadHostsDoesNotCreateAnything(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config")
	hosts, err := LoadHosts(path)
	if err != nil || hosts != nil {
		t.Fatalf("missing config should read as empty, got %v / %v", hosts, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("reading the config must not create directories or files")
	}
}

func TestExtraOptionsParsingAndFormatting(t *testing.T) {
	input := "ProxyJump=bastion.company.com; ForwardAgent=yes; PubKeyAcceptedKeyTypes=ssh-rsa"
	opts := parseExtraOptions(input)
	if opts["ProxyJump"] != "bastion.company.com" || opts["ForwardAgent"] != "yes" || opts["PubKeyAcceptedKeyTypes"] != "ssh-rsa" {
		t.Fatalf("unexpected parsed options: %#v", opts)
	}

	formatted := formatExtraOptions(opts)
	expected := "ForwardAgent=yes; ProxyJump=bastion.company.com; PubKeyAcceptedKeyTypes=ssh-rsa"
	if formatted != expected {
		t.Fatalf("expected formatted string %q, got %q", expected, formatted)
	}

	host := HostEntry{
		Alias:      "my-host",
		HostName:   "1.2.3.4",
		RawOptions: opts,
	}
	formattedHost := formatHost(host)
	for _, line := range []string{
		"  ForwardAgent yes",
		"  ProxyJump bastion.company.com",
		"  PubKeyAcceptedKeyTypes ssh-rsa",
	} {
		if !strings.Contains(formattedHost, line) {
			t.Errorf("expected host block to contain %q, got:\n%s", line, formattedHost)
		}
	}
}
