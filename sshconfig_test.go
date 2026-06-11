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

	// 1. Loading with no file should default to Nord (idx 0)
	if err := a.loadTheme(); err != nil {
		t.Fatal(err)
	}
	if a.activeTheme != 0 {
		t.Fatalf("expected default theme index 0, got %d", a.activeTheme)
	}
	if Themes[a.activeTheme].Name != "Nord" {
		t.Fatalf("expected default theme Nord, got %s", Themes[a.activeTheme].Name)
	}
	if tnBlue != Themes[0].Blue {
		t.Fatalf("expected blue variable to be Nord Blue, got %q", tnBlue)
	}

	// 2. Cycle theme
	a.cycleTheme()
	if a.activeTheme != 1 {
		t.Fatalf("expected cycled theme index 1, got %d", a.activeTheme)
	}
	if Themes[a.activeTheme].Name != "Catppuccin Mocha" {
		t.Fatalf("expected Catppuccin Mocha theme, got %s", Themes[a.activeTheme].Name)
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

func TestFileWriteHelperCalled(t *testing.T) {
	called := false
	var savedData []byte
	var savedPath string

	// Backup the original FileWriteHelper
	oldHelper := FileWriteHelper
	defer func() { FileWriteHelper = oldHelper }()

	FileWriteHelper = func(path string, data []byte) error {
		called = true
		savedPath = path
		savedData = data
		return nil
	}

	path := filepath.Join(t.TempDir(), "config")
	err := AppendHost(path, HostEntry{
		Alias:    "test-helper",
		HostName: "1.1.1.1",
	})
	if err != nil {
		t.Fatal(err)
	}

	if !called {
		t.Fatal("expected FileWriteHelper to be called")
	}
	if savedPath != path {
		t.Errorf("expected path %q, got %q", path, savedPath)
	}
	if !strings.Contains(string(savedData), "Host test-helper") {
		t.Errorf("expected data to contain host block, got:\n%s", string(savedData))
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
