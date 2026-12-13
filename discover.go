package main

import (
	"os"
	"path/filepath"
	"strings"
)

const gameFile = "SlopePlus1.3.1Web.data.unityweb"

// Search only common install locations and known game layouts. Avoid
// traversing unrelated downloads or recursively walking the home folder.
func gameRoots(replayPath string) []string {
	var roots []string
	if replayPath != "" {
		roots = append(roots, filepath.Dir(replayPath))
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	if cwd, err := os.Getwd(); err == nil {
		roots = append(roots, cwd)
	}
	var libraries []string
	if home, err := os.UserHomeDir(); err == nil {
		libraries = append(libraries, filepath.Join(home, "Downloads"), filepath.Join(home, "Games"), filepath.Join(home, ".config", "itch", "apps"))
	}
	if config, err := os.UserConfigDir(); err == nil {
		libraries = append(libraries, filepath.Join(config, "itch", "apps"))
	}
	for _, dir := range libraries {
		roots = append(roots, dir)
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if entry.IsDir() && strings.Contains(strings.ToLower(entry.Name()), "slope") {
				roots = append(roots, filepath.Join(dir, entry.Name()))
			}
		}
	}
	return roots
}

func discoverScene(saved, replayPath string) meshResult {
	if override := os.Getenv("SLOPE_PLUS_BUNDLE"); override != "" {
		m, err := readBundle(override)
		return meshResult{override, m, err}
	}
	seen := map[string]bool{}
	var failure meshResult
	try := func(path string) meshResult {
		if path == "" || seen[path] {
			return meshResult{}
		}
		seen[path] = true
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return meshResult{}
		}
		m, err := readBundle(path)
		if err != nil && failure.err == nil {
			failure = meshResult{path, nil, err}
		}
		return meshResult{path, m, err}
	}
	if found := try(saved); found.meshes != nil {
		return found
	}
	for _, root := range gameRoots(replayPath) {
		if found := try(filepath.Join(root, gameZip)); found.meshes != nil {
			return found
		}
		for _, dir := range []string{"", "Build", "web/Build", "WebGL/Build"} {
			for _, name := range []string{gameFile, strings.TrimSuffix(gameFile, ".unityweb")} {
				if found := try(filepath.Join(root, dir, name)); found.meshes != nil {
					return found
				}
			}
		}
	}
	return failure
}
