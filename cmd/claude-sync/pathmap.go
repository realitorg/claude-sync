package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tawanorg/claude-sync/internal/config"
	"github.com/tawanorg/claude-sync/internal/sync"
)

func mapCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "map",
		Short: "Map local folders to names shared across devices",
		Long: `Sessions and memory are stored per folder. A folder that lives at a
different place on each device (~/workspace on a Mac, D:/perso on Windows) is
mapped to the same name on every device, so its sessions follow you.

  claude-sync map                          # mappings here and names seen remotely
  claude-sync map add D:/perso WORKSPACE   # map, migrate, then pull
  claude-sync map remove WORKSPACE

The home directory is mapped automatically (HOME).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMapList()
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:     "list",
			Aliases: []string{"ls"},
			Short:   "Show mappings and the names used remotely",
			RunE: func(cmd *cobra.Command, args []string) error {
				return runMapList()
			},
		},
		mapAddCmd(),
		mapRemoveCmd(),
	)
	return cmd
}

func runMapList() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	home, _ := os.UserHomeDir()
	byToken := map[string]string{"HOME": home}
	for p, token := range cfg.PathMap {
		byToken[token] = p
	}

	fmt.Printf("%sMappings on this device%s\n", colorBold, colorReset)
	for _, token := range sortedKeys(byToken) {
		fmt.Printf("  %s%-12s%s %s\n", colorCyan, token, colorReset, byToken[token])
	}

	syncer, err := sync.NewSyncer(cfg, true)
	if err != nil {
		return err
	}
	remote, err := syncer.RemoteTokens(context.Background())
	if err != nil {
		fmt.Printf("\n%s! remote not reachable: %v%s\n", colorYellow, err, colorReset)
		return nil
	}
	if len(remote) == 0 {
		return nil
	}

	fmt.Printf("\n%sNames used remotely%s\n", colorBold, colorReset)
	var missing []string
	for _, token := range sortedKeys(remote) {
		if _, ok := byToken[token]; ok {
			fmt.Printf("  %s✓%s %-12s %d files\n", colorGreen, colorReset, token, remote[token])
		} else {
			fmt.Printf("  %s!%s %-12s %d files, not mapped here\n", colorYellow, colorReset, token, remote[token])
			missing = append(missing, token)
		}
	}
	for _, token := range missing {
		fmt.Printf("\n%sTo get them: claude-sync map add <folder> %s%s\n", colorDim, token, colorReset)
	}
	return nil
}

func mapAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <folder> <NAME>",
		Short: "Map a folder to a shared name, then migrate and pull",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := mapFolder(args[0])
			if err != nil {
				return err
			}
			token := strings.ToUpper(args[1])

			cfg, err := config.Load()
			if err != nil {
				return err
			}
			next := make(map[string]string, len(cfg.PathMap)+1)
			for p, t := range cfg.PathMap {
				if sameFolder(p, dir) {
					continue
				}
				if t == token {
					return fmt.Errorf("%s is already mapped to %s here: claude-sync map remove %s first", token, p, token)
				}
				next[p] = t
			}
			next[dir] = token
			if err := sync.ValidatePathMap(next); err != nil {
				return err
			}
			cfg.PathMap = next
			if err := config.Save(cfg); err != nil {
				return err
			}
			fmt.Printf("%s✓%s Mapped %s → %s\n", colorGreen, colorReset, dir, token)

			if err := runMapMigrate(cfg); err != nil {
				return err
			}
			return pullCmd().RunE(cmd, nil)
		},
	}
}

// runMapMigrate moves this device's sessions already pushed under the old,
// machine-specific keys to the new shared name.
func runMapMigrate(cfg *config.Config) error {
	release, skip, err := lockSync()
	if skip {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()

	syncer, err := sync.NewSyncer(cfg, true)
	if err != nil {
		return err
	}
	result, err := syncer.MigratePaths(context.Background())
	if err != nil {
		return err
	}
	if len(result.Migrated) > 0 {
		fmt.Printf("%s✓%s Moved %d files already pushed from this device\n", colorGreen, colorReset, len(result.Migrated))
	}
	if len(result.Errors) > 0 {
		return fmt.Errorf("%d files not moved, first: %v", len(result.Errors), result.Errors[0])
	}
	return nil
}

func mapRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <folder|NAME>",
		Short: "Remove a mapping",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			dir, _ := mapFolder(args[0])
			removed := ""
			for p, t := range cfg.PathMap {
				if t == strings.ToUpper(args[0]) || (dir != "" && sameFolder(p, dir)) {
					removed = p + " → " + t
					delete(cfg.PathMap, p)
				}
			}
			if removed == "" {
				return fmt.Errorf("no mapping for %s", args[0])
			}
			if err := config.Save(cfg); err != nil {
				return err
			}
			fmt.Printf("%s✓%s Removed %s\n", colorGreen, colorReset, removed)
			return nil
		},
	}
}

// mapFolder returns the absolute path of an existing folder, with forward
// slashes on Windows as path_map expects.
func mapFolder(arg string) (string, error) {
	if strings.HasPrefix(arg, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		arg = filepath.Join(home, arg[1:])
	}
	dir, err := filepath.Abs(arg)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder on this device", dir)
	}
	if runtime.GOOS == "windows" {
		dir = filepath.ToSlash(dir)
	}
	return strings.TrimRight(dir, "/"), nil
}

func sameFolder(a, b string) bool {
	a = strings.TrimRight(filepath.ToSlash(a), "/")
	b = strings.TrimRight(filepath.ToSlash(b), "/")
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// unmappedNote sums up the remote files a pull skipped because their name is
// not mapped on this device.
func unmappedNote(unmapped map[string]int) string {
	var parts []string
	for _, token := range sortedKeys(unmapped) {
		parts = append(parts, fmt.Sprintf("%d files under %s skipped (claude-sync map add <folder> %s)", unmapped[token], token, token))
	}
	return strings.Join(parts, " · ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
