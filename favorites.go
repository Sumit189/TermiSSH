package main

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func defaultFavoritesPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), ".termissh-favorites")
}

func LoadFavorites(path string) (map[string]bool, error) {
	favorites := make(map[string]bool)
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return favorites, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		alias := strings.TrimSpace(scanner.Text())
		if alias != "" && !strings.HasPrefix(alias, "#") {
			favorites[alias] = true
		}
	}
	return favorites, scanner.Err()
}

func SaveFavorites(path string, favorites map[string]bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	aliases := make([]string, 0, len(favorites))
	for alias, pinned := range favorites {
		if pinned {
			aliases = append(aliases, alias)
		}
	}
	sort.Strings(aliases)

	var b strings.Builder
	for _, alias := range aliases {
		b.WriteString(alias)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}
